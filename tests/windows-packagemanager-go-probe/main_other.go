//go:build !windows || !amd64

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "este probe de PackageManager solo se compila para Windows AMD64")
	os.Exit(2)
}
