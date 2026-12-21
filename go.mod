module github.com/403-html/keerelay

go 1.26.0

toolchain go1.26.12

require (
	codeberg.org/puregotk/puregotk v0.0.0-20261003054014-d92056b0aa41
	fyne.io/systray v1.12.2
	github.com/fsnotify/fsnotify v1.10.1
	github.com/godbus/dbus/v5 v5.2.2
	github.com/ncruces/zenity v0.10.15
	github.com/tobischo/gokeepasslib/v3 v3.7.1
	github.com/zalando/go-keyring v0.2.9
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
)

require (
	codeberg.org/puregotk/purego v0.0.0-20260224095105-2513c838cb80 // indirect
	github.com/akavel/rsrc v0.10.2 // indirect
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/dchest/jsmin v1.0.0 // indirect
	github.com/josephspurrier/goversioninfo v1.7.0 // indirect
	github.com/randall77/makefat v0.0.0-20260406194835-1b91746796b7 // indirect
	github.com/tobischo/argon2 v0.2.0 // indirect
	golang.org/x/crypto v0.58.0 // indirect
	golang.org/x/image v0.45.0 // indirect
)

// Patched copy that keeps unknown XML elements. See third_party/PATCHES.md.
replace github.com/tobischo/gokeepasslib/v3 => ./third_party/gokeepasslib
