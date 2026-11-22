package web

import "embed"

//go:embed index.html login.html
var files embed.FS

func Index() ([]byte, error) {
	return files.ReadFile("index.html")
}

func Login() ([]byte, error) {
	return files.ReadFile("login.html")
}
