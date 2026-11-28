// Package gosrc provides tools for writing generated Go source.
package gosrc

import (
	"strings"
	"unicode"
)

// initialisms are the acronyms written in all caps inside Go names. The list is the same as gqlgen's
// templates.CommonInitialisms, because gqlgen's modelgen generates the models, and gqlgenc and modelgen must not
// produce different Go names from the same GraphQL name.
var initialisms = map[string]bool{
	"ACL":   true,
	"API":   true,
	"ASCII": true,
	"CPU":   true,
	"CSS":   true,
	"CSV":   true,
	"DNS":   true,
	"EOF":   true,
	"GUID":  true,
	"HTML":  true,
	"HTTP":  true,
	"HTTPS": true,
	"ICMP":  true,
	"ID":    true,
	"IP":    true,
	"JSON":  true,
	"KVK":   true,
	"LHS":   true,
	"PDF":   true,
	"PGP":   true,
	"QPS":   true,
	"QR":    true,
	"RAM":   true,
	"RHS":   true,
	"RPC":   true,
	"SLA":   true,
	"SMTP":  true,
	"SQL":   true,
	"SSH":   true,
	"SVG":   true,
	"TCP":   true,
	"TLS":   true,
	"TTL":   true,
	"UDP":   true,
	"UI":    true,
	"UID":   true,
	"URI":   true,
	"URL":   true,
	"UTF8":  true,
	"UUID":  true,
	"VM":    true,
	"XML":   true,
	"XMPP":  true,
	"XSRF":  true,
	"XSS":   true,
	"AWS":   true,
	"GCP":   true,
}

// ToGo turns a GraphQL name into an exported Go name. It splits the name into words at delimiters (_, -,
// whitespace) and at transitions from lowercase to uppercase, capitalizes the first letter of each word, and joins
// them. Initialisms (ID, URL, etc.) stay in all caps.
//
//	getUser → GetUser, user_id → UserID, TO_CAMEL → ToCamel, RelatedURLs → RelatedURLs
//
// "_" is returned as "_". The result is the same as gqlgen's templates.ToGo (it copies the same rules).
func ToGo(name string) string {
	if name == "_" {
		return "_"
	}

	var goName strings.Builder
	walkWords(name, func(w word) {
		goName.WriteString(w.goSpelling())
	})

	return goName.String()
}

// word is one of the words a name is split into.
type word struct {
	// text is the original spelling of the word.
	text string
	// isInitialism reports whether the word is itself an initialism (id, ID, and Id are all the initialism ID).
	isInitialism bool
	// hasInitialism reports whether the word starts with an initialism (URLs starts with the initialism URL).
	hasInitialism bool
}

// goSpelling returns the spelling of the word inside a Go name.
func (w word) goSpelling() string {
	switch {
	case w.isInitialism:
		// id → ID
		return strings.ToUpper(w.text)
	case !w.hasInitialism && (strings.ToUpper(w.text) == w.text || strings.ToLower(w.text) == w.text):
		// FOO, foo → Foo. Words that mix upper and lower case (FOo) and words starting with an initialism (URLs) stay as is.
		return upperFirst(strings.ToLower(w.text))
	default:
		return w.text
	}
}

// walkWords splits name into words and calls f for each word.
//
// It copies gqlgen's wordWalker, which is based on golint's lintName
// (https://github.com/golang/lint/blob/06c8688daad7faa9da5a0c2f163a3d14aac986ca/lint.go#L679).
func walkWords(name string, f func(word)) {
	runes := []rune(strings.TrimFunc(name, isDelimiter))
	start, i := 0, 0 // the start of the current word and the position being read
	hasInitialism := false
	for i+1 <= len(runes) {
		endOfWord := false
		switch {
		case i+1 == len(runes):
			endOfWord = true
		case isDelimiter(runes[i+1]):
			// Skip the run of delimiters and shift the rest forward.
			endOfWord = true
			n := 1
			for i+n+1 < len(runes) && isDelimiter(runes[i+n+1]) {
				n++
			}

			// Keep a single delimiter between two digits (do not turn v1_2 into v12).
			if i+n+1 < len(runes) && unicode.IsDigit(runes[i]) && unicode.IsDigit(runes[i+n+1]) {
				n--
			}

			copy(runes[i+1:], runes[i+n+1:])
			runes = runes[:len(runes)-n]
		case unicode.IsLower(runes[i]) && !unicode.IsLower(runes[i+1]):
			// A transition from a lowercase letter to a non-lowercase character.
			endOfWord = true
		}
		i++

		// [start, i) is the word read so far.
		text := string(runes[start:i])
		if !endOfWord {
			// If an initialism is not followed by a lowercase letter, split the word there (IDFoo → ID, Foo).
			// Do not split when lowercase letters follow (URLs is one word).
			if !initialisms[text] || unicode.IsLower(runes[i]) {
				if initialisms[text] {
					hasInitialism = true
				}

				continue
			}
		}

		isInitialism := false
		if upper := strings.ToUpper(text); initialisms[upper] {
			// When the first two letters of the word are ID or IP and the letter two positions later is uppercase,
			// do not split them off as an initialism (do not split IDENTITIES into ID, ENTITIES or IPHONE into IP, HONE).
			if upper == "ID" || upper == "IP" {
				if rest := runes[start:]; text == string(rest[:2]) && !endOfWord && len(rest) > 3 && unicode.IsUpper(rest[3]) {
					continue
				}
			}
			hasInitialism = true
			isInitialism = true
		}

		f(word{text: text, isInitialism: isInitialism, hasInitialism: hasInitialism})
		hasInitialism = false
		start = i
	}
}

// isDelimiter reports whether c is a word delimiter (_, -, whitespace).
func isDelimiter(c rune) bool {
	return c == '-' || c == '_' || unicode.IsSpace(c)
}

// upperFirst uppercases the first character of s.
func upperFirst(s string) string {
	if s == "" {
		return ""
	}

	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])

	return string(runes)
}
