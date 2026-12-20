module github.com/403-html/keerelay

go 1.26.0

toolchain go1.26.12

require (
	github.com/fsnotify/fsnotify v1.10.1
	github.com/tobischo/gokeepasslib/v3 v3.7.1
	github.com/zalando/go-keyring v0.2.9
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
)

require (
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/tobischo/argon2 v0.2.0 // indirect
	golang.org/x/crypto v0.58.0 // indirect
)

// Patched copy that keeps unknown XML elements. See third_party/PATCHES.md.
replace github.com/tobischo/gokeepasslib/v3 => ./third_party/gokeepasslib
