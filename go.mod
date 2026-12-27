module github.com/orgmio/qcsh

go 1.27.5

require (
	github.com/andybalholm/brotli v1.3.0
	github.com/apernet/quic-go v0.67.1-0.20261224231705-6f76cf5b5d74
	github.com/creack/pty v1.1.24
	github.com/msteinert/pam/v2 v2.1.0
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/spf13/cobra v1.10.2
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
)

require (
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/refraction-networking/utls v1.8.2 // indirect
	github.com/spf13/pflag v1.1.0 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/net v0.65.0 // indirect
)

replace github.com/apernet/quic-go => ./third_party/quic-go
