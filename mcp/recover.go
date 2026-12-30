package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// RecoverFunc is called when a tool, resource or prompt handler panics. It
// receives the recovered value (whatever was passed to panic) and returns an
// error to be reported to the client. A nil error is replaced with a generic one,
// so that a panic is never reported as a success.
//
// This matches the signature and semantics of gqlgen's RecoverFunc.
//
// Example:
//
//	server.New(resolver, server.WithRecoverFunc(func(ctx context.Context, err any) error {
//	    log.Error("handler panic", "err", err)
//	    return errors.New("internal server error")
//	}))
type RecoverFunc func(ctx context.Context, err any) error

var errInternal = errors.New("internal system error")

// DefaultRecoverFunc prints the panic and stack trace to stderr and returns a
// generic internal error. This matches gqlgen's DefaultRecover behavior.
func DefaultRecoverFunc(_ context.Context, err any) error {
	fmt.Fprintln(os.Stderr, err)
	fmt.Fprintln(os.Stderr)
	debug.PrintStack()

	return errInternal
}

// Option configures the generated MCP server.
type Option func(*Options)

// Options holds configuration for the generated MCP server.
type Options struct {
	RecoverFunc RecoverFunc

	// ServerOptions is passed to the MCP SDK when the server is created.
	// Nil leaves capability inference to the SDK.
	ServerOptions *sdkmcp.ServerOptions
}

// WithRecoverFunc sets the panic recover function for all handlers.
// The recover function is called when a handler panics, and its return
// value is sent to the client in place of the panic.
func WithRecoverFunc(fn RecoverFunc) Option {
	return func(o *Options) {
		o.RecoverFunc = fn
	}
}

// WithServerOptions sets the MCP SDK options for the generated server.
// A nil value leaves capability inference to the SDK.
func WithServerOptions(opts *sdkmcp.ServerOptions) Option {
	return func(o *Options) {
		o.ServerOptions = opts
	}
}

// ApplyOptions applies the given options to an Options struct.
// If RecoverFunc is nil after applying options, it is set to DefaultRecoverFunc:
// recovery is always enabled, matching gqlgen's behavior.
func ApplyOptions(opts []Option) Options {
	var o Options
	for _, opt := range opts {
		opt(&o)
	}

	if o.RecoverFunc == nil {
		o.RecoverFunc = DefaultRecoverFunc
	}

	return o
}

// Recover converts a recovered panic value into the error to report to the
// client. It is called by the generated server and never returns nil.
func (o *Options) Recover(ctx context.Context, r any) error {
	if err := o.RecoverFunc(ctx, r); err != nil {
		return err
	}

	return errInternal
}
