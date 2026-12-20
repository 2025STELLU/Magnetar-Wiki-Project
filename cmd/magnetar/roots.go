package main

// Slim container images ship without a CA bundle, so TLS to the SMTP relay
// (and any other outbound HTTPS) failed to verify. The fallback roots are
// used only when the system has no certificate pool of its own.
import _ "golang.org/x/crypto/x509roots/fallback"
