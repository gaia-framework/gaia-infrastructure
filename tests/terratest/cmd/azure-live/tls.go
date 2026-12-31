package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"time"
)

const certManagerRelease = "cert-manager"

func (l *lab) credentials(ctx context.Context, host string) error {
	start := time.Now().Add(-time.Minute)
	ca := &x509.Certificate{Subject: pkix.Name{CommonName: "GAIA test CA"}, NotBefore: start, NotAfter: start.Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	leaf := &x509.Certificate{Subject: pkix.Name{CommonName: host}, DNSNames: []string{host}, NotBefore: start, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	var caKey *rsa.PrivateKey
	for _, pair := range []struct {
		name string
		cert *x509.Certificate
	}{{"ca", ca}, {"edge", leaf}} {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return err
		}
		if pair.cert == ca {
			caKey = key
		}
		pair.cert.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if err != nil {
			return err
		}
		der, err := x509.CreateCertificate(rand.Reader, pair.cert, ca, &key.PublicKey, caKey)
		if err != nil {
			return err
		}
		if err = os.WriteFile(l.file(pair.name+".pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
			return err
		}
		if err = os.WriteFile(l.file(pair.name+".key"), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0600); err != nil {
			return err
		}
	}
	return l.k(ctx, "-n", "gaia", "create", "secret", "tls", "gaia-gateway-tls", "--cert", l.file("edge.pem"), "--key", l.file("edge.key"))
}

func (l *lab) backendTLS(ctx context.Context, image string) error {
	if err := l.steps(ctx,
		[]string{"helm", "upgrade", "--install", certManagerRelease, certManagerRelease, "--repo", "https://charts.jetstack.io", "--version", "v1.21.3", "--set", "crds.enabled=true", "--namespace", certManagerRelease, "--create-namespace", "--wait", "--timeout", "8m"},
		[]string{"kubectl", "-n", "gaia", "create", "secret", "tls", "issuer-keypair", "--cert", l.file("ca.pem"), "--key", l.file("ca.key")},
		[]string{"kubectl", "-n", "gaia", "create", "secret", "generic", "gaia-backend-ca-public", "--from-file=ca.crt=" + l.file("ca.pem")},
	); err != nil {
		return err
	}
	for _, name := range []string{"backend-issuer", "gateway-issuer"} {
		if err := l.object(ctx, "apply", map[string]any{"apiVersion": "cert-manager.io/v1", "kind": "Issuer", "metadata": map[string]string{"name": name, "namespace": "gaia"}, "spec": map[string]any{"ca": map[string]string{"secretName": "issuer-keypair"}}}); err != nil {
			return err
		}
	}
	dir := l.file("gitops", "examples", "consumer-tls")
	if err := imageOverride(dir, image); err != nil {
		return err
	}
	if l.gatewayImage != "" {
		var err error
		dir, err = l.mcpOverlay(dir, l.gatewayImage)
		if err != nil {
			return err
		}
	}
	if err := l.steps(ctx,
		[]string{"kubectl", "apply", "-k", dir},
		[]string{"kubectl", "-n", "gaia", "wait", "--for=condition=Ready", "certificate/gaia-backend-tls", "--timeout=3m"},
		[]string{"kubectl", "-n", "gaia", "rollout", "status", "deploy/gaia-example", "--timeout=6m"},
	); err != nil {
		return err
	}
	for _, mode := range []string{"byo", "managed"} {
		if err := l.k(ctx, "apply", "-k", l.file("gitops", "examples", mode+"-https")); err != nil {
			return err
		}
		if err := l.k(ctx, "-n", "gaia", "wait", "--for=condition=Ready", "certificate/gaia-"+mode+"-edge-tls", "--timeout=3m"); err != nil {
			return err
		}
	}
	return nil
}
