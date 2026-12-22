package main

// AppVersion and AppRepo can be overridden at build time via -ldflags:
//   -X main.AppVersion=1.1.0 -X main.AppRepo=sejongY00/gfn-auto-vpn
var (
	AppVersion = "dev"
	AppRepo    = "sejongY00/gfn-auto-vpn"
)
