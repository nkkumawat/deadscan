// Package api is the public API of the fixture (matched by Public).
package api

import "example.com/public/internal/impl"

// Version is not used anywhere in the module.
const Version = "1"

// Client is not used anywhere in the module.
type Client struct {
	Name   string
	hidden int // want unused-field
}

// Do is not called anywhere in the module.
func (c *Client) Do() int { return impl.Used() + c.viaExported() }

func (c *Client) viaExported() int { return 1 }

func (c *Client) unexportedDead() {} // want unreachable-func

// Exported is not called anywhere in the module.
func Exported[T any](x T) T { return generic(x) }

func generic[T any](x T) T { return x }

func unexportedDead() {} // want unreachable-func

var unexportedVar int // want unused-var
