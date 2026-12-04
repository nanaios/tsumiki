//go:build tools

// Package deps pins modules that the packages of this repository use, so
// that `go mod tidy` keeps them while parts of the code are being written.
package deps

import (
	_ "github.com/coder/websocket"
	_ "github.com/google/jsonschema-go/jsonschema"
	_ "golang.org/x/image/font/basicfont"
	_ "golang.org/x/sys/windows"
)
