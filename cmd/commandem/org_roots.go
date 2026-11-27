package main

// orgTrustedRootsPEM is an extra certificate authority for org traffic. It is
// empty in every shipped build and nothing reads it from the environment: a
// variable anyone can set must never widen who the client trusts. The e2e
// suite builds a SEPARATE test binary with this file replaced by a build
// overlay (test/e2e/cli_fixture_overlay_test.go) that holds the test
// server's certificate.
var orgTrustedRootsPEM = ""
