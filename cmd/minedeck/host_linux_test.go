//go:build linux

package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func TestOpenWebViewLinuxDoesNotLogToken(t *testing.T) {
	var buf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(oldOut)

	secretTok := "supersecretlocaltoken0123456789"
	sig := make(chan os.Signal, 1)
	sig <- os.Interrupt

	ok := openWebView("http://127.0.0.1:27333/next/#token="+secretTok, sig, false)
	if !ok {
		t.Fatal("openWebView returned false")
	}
	if strings.Contains(buf.String(), secretTok) {
		t.Fatalf("startup log leaked token plaintext: %s", buf.String())
	}
}
