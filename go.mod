module github.com/403-html/keerelay

go 1.26.0

require (
	github.com/tobischo/gokeepasslib/v3 v3.7.1
	go.yaml.in/yaml/v3 v3.0.6
)

require (
	github.com/tobischo/argon2 v0.2.0 // indirect
	golang.org/x/crypto v0.58.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
)

// Patched copy that keeps unknown XML elements. See third_party/PATCHES.md.
replace github.com/tobischo/gokeepasslib/v3 => ./third_party/gokeepasslib
