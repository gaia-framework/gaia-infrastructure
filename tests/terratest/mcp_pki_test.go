package acceptance

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

// The signing keys only exist in the test runner's memory. Neither service receives them.
type testIssuer struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  []byte
}

func certificate(t *testing.T, dns string) *x509.Certificate {
	t.Helper()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	require.NoError(t, err)
	return &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: dns}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
}

func issue(t *testing.T, name string, parent *testIssuer, usage x509.ExtKeyUsage) testIssuer {
	t.Helper()
	cert := certificate(t, name)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	signer, issuer := key, cert
	if parent == nil {
		cert.BasicConstraintsValid = true
		cert.IsCA = true
		cert.KeyUsage |= x509.KeyUsageCertSign
	} else {
		signer = parent.key
		issuer = parent.cert
		cert.DNSNames = []string{name}
		cert.ExtKeyUsage = []x509.ExtKeyUsage{usage}
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, issuer, &key.PublicKey, signer)
	require.NoError(t, err)
	return testIssuer{cert, key, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}

func identitySecret(t *testing.T, secrets coreclient.SecretInterface, name, leafName, rootName string, leaf, root testIssuer) {
	t.Helper()
	key, err := x509.MarshalECPrivateKey(leaf.key)
	require.NoError(t, err)
	data := map[string][]byte{leafName + ".pem": leaf.pem, leafName + "-key.pem": pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key}), rootName + ".pem": root.pem}
	if dir := os.Getenv("GAIA_MCP_VAULT_INPUT"); dir != "" && (name == "mcp-gateway-tls" || name == "mcp-backend-tls") {
		values := map[string]string{}
		for file, contents := range data {
			values[file] = string(contents)
		}
		payload, err := json.Marshal(values)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), payload, 0600))
		return
	}
	_, err = secrets.Create(t.Context(), &v1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name}, Data: data}, metav1.CreateOptions{})
	require.NoError(t, err)
}

func TestPrepareMcpIdentities(t *testing.T) {
	if os.Getenv("GAIA_MCP_PREPARE") != "1" {
		t.Skip("creates fresh identities in a disposable namespace")
	}
	opts, client := workloadCluster(t)
	secrets := client.CoreV1().Secrets(opts.Namespace)
	server := issue(t, "server-test-ca", nil, 0)
	caller := issue(t, "client-test-ca", nil, 0)
	identitySecret(t, secrets, "mcp-gateway-tls", "gateway", "client-ca", issue(t, "mcp-gateway", &server, x509.ExtKeyUsageServerAuth), caller)
	identitySecret(t, secrets, "mcp-backend-tls", "backend", "server-ca", issue(t, "gaia-backend", &caller, x509.ExtKeyUsageClientAuth), server)
	identitySecret(t, secrets, "mcp-test-rotated", "backend", "server-ca", issue(t, "gaia-backend", &caller, x509.ExtKeyUsageClientAuth), server)
	identitySecret(t, secrets, "mcp-test-wrong", "backend", "server-ca", issue(t, "unrelated", &caller, x509.ExtKeyUsageClientAuth), server)
	stranger := issue(t, "other-test-ca", nil, 0)
	identitySecret(t, secrets, "mcp-test-untrusted", "backend", "server-ca", issue(t, "gaia-backend", &stranger, x509.ExtKeyUsageClientAuth), server)
}

func TestIdentitySecretDestinations(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GAIA_MCP_VAULT_INPUT", dir)
	root := issue(t, "test-ca", nil, 0)
	leaf := issue(t, "backend", &root, x509.ExtKeyUsageClientAuth)
	identitySecret(t, nil, "mcp-backend-tls", "backend", "server-ca", leaf, root)

	payload, err := os.ReadFile(filepath.Join(dir, "mcp-backend-tls.json"))
	require.NoError(t, err)
	var files map[string]string
	require.NoError(t, json.Unmarshal(payload, &files))
	require.Len(t, files, 3)
	require.Equal(t, string(leaf.pem), files["backend.pem"])
	require.Equal(t, string(root.pem), files["server-ca.pem"])
	require.True(t, strings.HasPrefix(files["backend-key.pem"], "-----BEGIN EC PRIVATE KEY-----"))

	received := make(chan v1.Secret, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var secret v1.Secret
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/namespaces/fixture/secrets" ||
			json.NewDecoder(r.Body).Decode(&secret) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- secret
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"kind":"Secret","apiVersion":"v1"}`))
	}))
	defer server.Close()
	client, err := coreclient.NewForConfig(&rest.Config{
		Host:          server.URL,
		ContentConfig: rest.ContentConfig{ContentType: "application/json"},
	})
	require.NoError(t, err)
	identitySecret(t, client.Secrets("fixture"), "mcp-test-rotated", "backend", "server-ca", leaf, root)
	require.Len(t, received, 1)
	submitted := <-received
	require.Equal(t, "mcp-test-rotated", submitted.Name)
	require.Len(t, submitted.Data, len(files))
	for name, contents := range files {
		require.True(t, string(submitted.Data[name]) == contents, "unexpected contents for %s", name)
	}
	require.NoFileExists(t, filepath.Join(dir, "mcp-test-rotated.json"))
}
