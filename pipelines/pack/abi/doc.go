// Package abi is the Starlark ABI of the package platform: every primitive
// of @test, @stand, @source, @ui and ctx as typed Go data (a registry of
// builtin descriptors) plus the Go shapes a test declaration resolves to.
// The descriptors are the single source for the host's argument checking
// and, later, for the LSP types and the documentation.
package abi
