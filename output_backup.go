package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"slices"

	"github.com/Yamashou/gqlgenc/v3/config"
)

// outputBackupSuffix is the suffix of a previous output file backed up only while generating. Because it does
// not end in .go, loading packages during generation does not read the backed-up file (it looks the same as
// if the output had been deleted).
const outputBackupSuffix = ".gqlgenc.bak"

// outputBackupState represents the state of one output file during generation.
//
//	backupOutput ──▶ PreviousSaved ──commit──▶ Committed
//	            └──▶ NoPrevious    ──restore─▶ Restored
//
// PreviousSaved and NoPrevious are unsettled states; each moves exactly once to Committed or Restored.
// commit and restore do not change the state when they fail, so restore can be retried after a failure.
type outputBackupState int

const (
	// outputBackupStatePreviousSaved means the previous output has been backed up to bakPath.
	outputBackupStatePreviousSaved outputBackupState = iota + 1
	// outputBackupStateNoPrevious means there was no previous output to back up.
	outputBackupStateNoPrevious
	// outputBackupStateCommitted means the generated result has been adopted.
	outputBackupStateCommitted
	// outputBackupStateRestored means the previous output has been restored.
	outputBackupStateRestored
)

// isSettled reports whether commit or restore has finished.
func (s outputBackupState) isSettled() bool {
	return s == outputBackupStateCommitted || s == outputBackupStateRestored
}

// outputBackup represents one output file backed up only while generating.
type outputBackup struct {
	path    string
	bakPath string
	state   outputBackupState
}

// backupOutputs backs up each configured output file (model, query, client).
//
// The outputs are moved out of the output locations before generation so that loading an output package as a
// binding target does not pick up types from the previous generated code as hand-written types. Backing them
// up instead of deleting them lets the previous outputs be restored when generation fails.
//
// Precondition: the working directory is the base of the output files' relative paths.
// Postcondition: on success, the configured output files are not in the output locations. On failure, the
// outputs backed up so far are restored before the error is returned.
func backupOutputs(cfg *config.Config, cache *packageCache) ([]*outputBackup, error) {
	outputs := outputConfigs(cfg)
	backups := make([]*outputBackup, 0, len(outputs))

	for _, output := range outputs {
		// Evict the output package from the cache. When one process handles multiple configurations, an earlier
		// configuration may have loaded this package including the files before the backup. Keeping that cache
		// would pick up the types of the backed-up previous generated code as bound types.
		cache.evict(output)

		backup, err := backupOutput(output.Filename)
		if err != nil {
			if restoreErr := restoreOutputBackups(backups); restoreErr != nil {
				return nil, fmt.Errorf("%w; failed to restore outputs: %w", err, restoreErr)
			}

			return nil, err
		}

		backups = append(backups, backup)
	}

	return backups, nil
}

// backupOutput backs up the file at path to path + outputBackupSuffix.
//
// A backup file disappears only through commit or restore. A backup file present at the start was left by a run
// interrupted before doing either, and it holds the last successful output. The file in the output location at
// that point is a partial write of the interrupted run, so it is removed rather than overwriting the backup
// file, and the remaining backup file is treated as the previous output.
//
// Postcondition: on success, there is no file at path. If there was a previous output, it exists only at bakPath.
func backupOutput(path string) (*outputBackup, error) {
	backup := &outputBackup{
		path:    path,
		bakPath: path + outputBackupSuffix,
		state:   outputBackupStateNoPrevious,
	}

	_, err := os.Stat(backup.bakPath)
	if err == nil {
		if err := os.Remove(backup.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("remove output of an interrupted run: %w", err)
		}

		backup.state = outputBackupStatePreviousSaved

		return backup, nil
	}

	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("stat output backup: %w", err)
	}

	if err := os.Rename(backup.path, backup.bakPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// There is no previous output (first generation).
			return backup, nil
		}

		return nil, fmt.Errorf("back up output: %w", err)
	}

	backup.state = outputBackupStatePreviousSaved

	return backup, nil
}

// restoreOutputBackups restores every unsettled backup (in the reverse order of backing up). It does nothing to
// settled backups, so calling it after commit or a second time changes nothing.
//
// Postcondition: on success, each previously unsettled backup that had a previous output is back in its output
// location, and no backup files remain.
func restoreOutputBackups(backups []*outputBackup) error {
	errs := make([]error, 0, len(backups))

	for _, backup := range slices.Backward(backups) {
		if err := backup.restore(); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// restore restores the previous output and moves an unsettled backup to Restored. It does nothing to a settled
// backup. It does not change the state when it fails.
func (b *outputBackup) restore() error {
	switch b.state {
	case outputBackupStateCommitted, outputBackupStateRestored:
		return nil
	case outputBackupStateNoPrevious:
		// There was no previous output, so remove the (possibly partial) file written by generation.
		if err := os.Remove(b.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove partial output: %w", err)
		}
	case outputBackupStatePreviousSaved:
		// Rename replaces the partial output. If the backup file is already gone, leave the output location alone.
		if err := os.Rename(b.bakPath, b.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("restore output: %w", err)
		}
	default:
		panic(fmt.Sprintf("output backup of %s: unknown state %d", b.path, b.state))
	}

	b.state = outputBackupStateRestored

	return nil
}

// outputCommitAction is what committing one output does to the files. It is decided for every output before
// touching any file.
type outputCommitAction int

const (
	// outputCommitActionNone means there is no backup file to clean up (no previous output, or already settled).
	outputCommitActionNone outputCommitAction = iota + 1
	// outputCommitActionDropBackup removes the backup file because generation left no file in the output location.
	outputCommitActionDropBackup
	// outputCommitActionKeepPrevious moves the backup file back to the output location because the generated
	// content is identical to it (keeping the previous modification time).
	outputCommitActionKeepPrevious
	// outputCommitActionKeepGenerated removes the backup file because the generated content differs from it.
	outputCommitActionKeepGenerated
)

// commitOutputBackups adopts the generated result. For outputs whose generated content is identical to the
// previous one, it restores the previous file to keep its modification time; for outputs that differ, it keeps
// the generated file.
//
// It works in two phases to avoid adopting only some outputs while the rest are restored: it first checks and
// reads every output, and only after all of them pass does it remove or restore the backup files.
//
// Precondition: generation (including removePackageClauseOnlyModel) has finished.
// Postcondition: on success, every backup is settled and no backup files remain. If it fails in the checking
// phase, no backup is settled and no file has been changed.
func commitOutputBackups(backups []*outputBackup) error {
	actions := make([]outputCommitAction, 0, len(backups))

	for _, backup := range backups {
		action, err := backup.planCommit()
		if err != nil {
			return err
		}

		actions = append(actions, action)
	}

	for i, backup := range backups {
		if err := backup.applyCommit(actions[i]); err != nil {
			return err
		}
	}

	return nil
}

// planCommit decides what commit does to this output, without changing any file.
func (b *outputBackup) planCommit() (outputCommitAction, error) {
	if b.state != outputBackupStatePreviousSaved {
		return outputCommitActionNone, nil
	}

	genInfo, err := os.Stat(b.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Generation left nothing in the output location, e.g. a model file without declarations was removed.
			return outputCommitActionDropBackup, nil
		}

		return 0, fmt.Errorf("read generated output: %w", err)
	}
	if genInfo.IsDir() {
		return 0, fmt.Errorf("read generated output: %s is a directory", b.path)
	}

	bakInfo, err := os.Stat(b.bakPath)
	if err != nil {
		return 0, fmt.Errorf("read output backup: %w", err)
	}
	if bakInfo.IsDir() {
		return 0, fmt.Errorf("read output backup: %s is a directory", b.bakPath)
	}
	if genInfo.Size() != bakInfo.Size() {
		return outputCommitActionKeepGenerated, nil
	}

	equal, err := filesEqual(b.path, b.bakPath)
	if err != nil {
		return 0, err
	}
	if equal {
		return outputCommitActionKeepPrevious, nil
	}

	return outputCommitActionKeepGenerated, nil
}

// filesEqual compares two regular files of equal expected size in fixed-size stack chunks without allocating
// full-file buffers on the heap.
func filesEqual(generatedPath, backupPath string) (bool, error) {
	genFile, err := os.Open(generatedPath)
	if err != nil {
		return false, fmt.Errorf("read generated output: %w", err)
	}
	defer func() { _ = genFile.Close() }()

	bakFile, err := os.Open(backupPath)
	if err != nil {
		return false, fmt.Errorf("read output backup: %w", err)
	}
	defer func() { _ = bakFile.Close() }()

	var genBuf, bakBuf [32 * 1024]byte
	for {
		genN, genErr := io.ReadFull(genFile, genBuf[:])
		if genErr != nil && !errors.Is(genErr, io.EOF) && !errors.Is(genErr, io.ErrUnexpectedEOF) {
			return false, fmt.Errorf("read generated output: %w", genErr)
		}

		bakN, bakErr := io.ReadFull(bakFile, bakBuf[:])
		if bakErr != nil && !errors.Is(bakErr, io.EOF) && !errors.Is(bakErr, io.ErrUnexpectedEOF) {
			return false, fmt.Errorf("read output backup: %w", bakErr)
		}

		if genN != bakN || !bytes.Equal(genBuf[:genN], bakBuf[:bakN]) {
			return false, nil
		}
		if errors.Is(genErr, io.EOF) || errors.Is(genErr, io.ErrUnexpectedEOF) {
			return errors.Is(bakErr, io.EOF) || errors.Is(bakErr, io.ErrUnexpectedEOF), nil
		}
	}
}

// applyCommit performs what planCommit decided and moves an unsettled backup to Committed. It does nothing to a
// settled backup. It does not change the state when it fails, so restore can still bring back the previous output.
//
// Precondition: action is the value b.planCommit returned without error, and the files have not changed since.
func (b *outputBackup) applyCommit(action outputCommitAction) error {
	if b.state.isSettled() {
		return nil
	}

	switch action {
	case outputCommitActionNone:
	case outputCommitActionDropBackup, outputCommitActionKeepGenerated:
		if err := os.Remove(b.bakPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove output backup: %w", err)
		}
	case outputCommitActionKeepPrevious:
		// Rename replaces the generated file and keeps the previous modification time.
		if err := os.Rename(b.bakPath, b.path); err != nil {
			return fmt.Errorf("restore unchanged output: %w", err)
		}
	default:
		panic(fmt.Sprintf("output backup of %s: unknown commit action %d", b.path, action))
	}

	b.state = outputBackupStateCommitted

	return nil
}

// removePackageClauseOnlyModel removes a model file that has no declarations (only a package clause).
//
// gqlgen's modelgen calls gqlgenc's usage filter after deciding whether there are types to generate. When the
// filter excludes every type, a file with only a package clause is written, so the file is removed to produce the
// same output as when no model is generated.
func removePackageClauseOnlyModel(cfg *config.Config, cache *packageCache) error {
	model := &cfg.ModelGen
	if !model.IsDefined() || !isPackageClauseOnly(model.Filename) {
		return nil
	}

	if err := os.Remove(model.Filename); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove empty model file: %w", err)
	}

	// Make later configurations reload the package in its state after the file was removed.
	cache.evict(model)

	return nil
}

// isPackageClauseOnly reports whether filename can be parsed as a Go file and has no declarations.
// It returns false for files that do not exist or cannot be parsed.
//
// Generated model files can be hundreds of kilobytes, so only the first 4 KiB are inspected first: if a top-level
// declaration keyword appears right after the package clause, the file cannot have zero declarations.
func isPackageClauseOnly(filename string) bool {
	f, err := os.Open(filename)
	if err != nil {
		return false
	}
	var prefix [4096]byte
	n, readErr := io.ReadFull(f, prefix[:])
	_ = f.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return false
	}

	if n < len(prefix) {
		file, parseErr := parser.ParseFile(token.NewFileSet(), filename, prefix[:n], parser.SkipObjectResolution)
		if parseErr != nil {
			return false
		}

		return len(file.Decls) == 0
	}

	if hasDeclarationInPrefix(prefix[:n]) {
		return false
	}

	file, err := parser.ParseFile(token.NewFileSet(), filename, nil, parser.SkipObjectResolution)
	if err != nil {
		return false
	}

	return len(file.Decls) == 0
}

func hasDeclarationInPrefix(prefix []byte) bool {
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile("", fset.Base(), len(prefix)), prefix, nil, 0)

	_, tok, _ := s.Scan()
	if tok != token.PACKAGE {
		return false
	}
	_, tok, _ = s.Scan()
	if tok != token.IDENT {
		return false
	}
	_, tok, _ = s.Scan()
	if tok != token.SEMICOLON {
		return false
	}
	_, tok, _ = s.Scan()
	switch tok {
	case token.IMPORT, token.CONST, token.TYPE, token.VAR, token.FUNC:
		return true
	default:
		return false
	}
}
