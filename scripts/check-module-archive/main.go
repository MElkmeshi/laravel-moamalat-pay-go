package main

import (
	"fmt"
	"os"

	"golang.org/x/mod/zip"
)

func main() {
	if _, err := zip.CheckDir("../.."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Module archive is valid")
}
