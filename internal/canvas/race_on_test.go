//go:build race

package canvas

// raceBuild is true under go test -race, which adds an allocation to some draws.
const raceBuild = true
