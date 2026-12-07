package main

import (
	"net/netip"

	"minedeck/internal/web"
)

const (
	selfSignedCertFile = web.SelfSignedCertFilename
	selfSignedKeyFile  = web.SelfSignedKeyFilename
)

func generateSelfSignedCert(dataDir string, hosts []string, includeLocalNICs bool) (certPath, keyPath, fingerprint string, addedSANs []string, err error) {
	return web.GenerateSelfSignedCert(dataDir, hosts, includeLocalNICs)
}

func activeNonLoopbackNICIPs() []netip.Addr {
	return web.ActiveNonLoopbackLANIPs()
}
