package client

import (
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
)

type Client struct {
	settings settings
	endpoint string
}

// NewClient creates a client for query and mutation operations (Post, Get).
// Subscriptions use a separate client created with NewSubscriptionClient.
//
// gqlgenc does not own http.Client configuration: there are no built-in HTTP
// helper options. Customize the HTTP behaviour (headers, auth, timeouts,
// logging, test transports) by writing your own HTTPOption that returns the
// http.Client to use, and change how variables are encoded with
// MarshalOptions. See the README for the rationale and examples.
func NewClient(endpoint string, options ...Option) *Client {
	return &Client{
		settings: newSettings(options),
		endpoint: endpoint,
	}
}

// Option configures a client, or a single call when passed to Post, Get or
// Subscribe. Options passed to a call apply after the client's own and affect
// only that call. An Option is either an HTTPOption you write or the result of
// MarshalOptions; code outside gqlgenc cannot implement Option. A nil Option is
// ignored.
type Option interface {
	apply(s *settings)
}

// HTTPOption configures the http.Client a client uses. It returns the client to
// use, which should be a copy, so an HTTPOption never mutates a shared
// http.Client such as http.DefaultClient. gqlgenc ships no HTTPOptions; you
// write your own. When several are passed, each receives the http.Client the
// previous one returned, so a later one wraps the transport of an earlier one.
type HTTPOption func(*http.Client) *http.Client

func (o HTTPOption) apply(s *settings) {
	if o != nil {
		s.httpClient = o(s.httpClient)
	}
}

// MarshalOptions returns an Option that adds json/v2 options used to encode
// the variables of a request (Post, Get and Subscribe). It does not affect how
// responses are decoded. When several are passed, a later option of the same
// kind wins. For example, json.FormatNilSliceAsNull(true) and
// json.FormatNilMapAsNull(true) send nil slices and maps as null instead of
// the json/v2 defaults [] and {}.
//
// Marshalers passed with json.WithMarshalers are kept together with gqlgenc's
// own marshalers, which take precedence for graphql.Upload and
// graphql.Omittable. The options change the JSON the server receives, so do
// not pass ones the server cannot read, such as json.StringifyNumbers.
func MarshalOptions(opts ...json.Options) Option {
	return marshalOptions(slices.Clone(opts))
}

type marshalOptions []json.Options

func (o marshalOptions) apply(s *settings) {
	s.marshalOptions = append(s.marshalOptions, o...)
}

// settings is what Options configure.
type settings struct {
	httpClient *http.Client
	// marshalOptions are the json/v2 options from MarshalOptions, in the order they were passed.
	marshalOptions []json.Options
}

// newSettings returns the settings with options applied on top of http.DefaultClient.
func newSettings(options []Option) settings {
	return settings{httpClient: http.DefaultClient}.with(options)
}

// with returns a copy of s with options applied. It never mutates s: the copy
// appends to a clipped marshalOptions, so it never writes into the backing
// array that s, and other calls of the same client, share.
func (s settings) with(options []Option) settings {
	s.marshalOptions = slices.Clip(s.marshalOptions)
	for _, option := range options {
		if option != nil {
			option.apply(&s)
		}
	}

	return s
}

// encodeOptions returns the json/v2 options for encoding variables: the options
// from MarshalOptions, followed by gqlgenc's own marshalers joined with the
// caller's. A later json.WithMarshalers replaces an earlier one, so the
// caller's marshalers are collected and joined after own, which then takes
// precedence for the types it handles.
func encodeOptions(own *json.Marshalers, marshalOpts ...json.Options) json.Options {
	marshalers := []*json.Marshalers{own}
	for _, opts := range marshalOpts {
		if m, ok := json.GetOption(opts, json.WithMarshalers); ok && m != nil {
			marshalers = append(marshalers, m)
		}
	}

	return json.JoinOptions(append(slices.Clone(marshalOpts), json.WithMarshalers(json.JoinMarshalers(marshalers...)))...)
}

// withOptions returns a shallow copy of c with the per-call options applied.
// It never mutates c, so options passed to Post or Get affect only that call.
func (c *Client) withOptions(options ...Option) *Client {
	cc := *c
	cc.settings = c.settings.with(options)

	return &cc
}

// do sends req and decodes the response into a new Res. The returned Res is never nil, even with an error.
func (c *Client) do[Res any](req *http.Request) (*Res, error) {
	resp, err := c.settings.httpClient.Do(req)
	if err != nil {
		return new(Res), fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	return parseResponse[Res](resp)
}
