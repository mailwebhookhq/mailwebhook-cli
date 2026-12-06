package cli_test

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var (
	archiveFlag         = flag.String("cli-archive", "", "Native GoReleaser archive to extract and smoke-test")
	requireArchiveHTTPS = flag.Bool("cli-archive-require-https", false, "Fail if the native archive HTTPS check cannot run")
)

// TestArchiveSmoke tests an actual release archive and the binary extracted from it.
func TestArchiveSmoke(t *testing.T) {
	if *archiveFlag == "" {
		t.Skip("pass -cli-archive to smoke-test a release archive")
	}
	extension := ".tar.gz"
	if runtime.GOOS == "windows" {
		extension = ".zip"
	}
	if suffix := "_" + runtime.GOOS + "_" + runtime.GOARCH + extension; !strings.HasSuffix(*archiveFlag, suffix) {
		t.Fatalf("archive does not match the test runner platform, want suffix %q", suffix)
	}
	binary := extractArchive(t, *archiveFlag)
	t.Run("offline help", func(t *testing.T) {
		result := (invocation{
			binary: binary, apiURL: "http://127.0.0.1:1",
			args: []string{"--help"},
		}).run(t)
		if result.exit != 0 || !strings.Contains(result.stdout, "mailwebhook") || result.stderr != "" {
			t.Fatalf("want successful offline help, got %+v", result)
		}
	})
	t.Run("authenticated read", func(t *testing.T) {
		// Native trust on macOS and Windows requires an OS certificate store.
		// Only the disposable release runners may change that store.
		if runtime.GOOS != "linux" && (os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted") {
			if *requireArchiveHTTPS {
				t.Fatal("this platform requires a disposable GitHub-hosted runner to run the archive HTTPS check")
			}
			t.Skip("native HTTPS smoke on macOS and Windows runs on a disposable GitHub-hosted runner")
		}
		tlsConfig, root := archiveFixtureTLS(t)
		certFile := trustArchiveFixture(t, root)
		const response = `{"items":[],"next_cursor":null}`
		recorder := startHTTPSRecorder(t, tlsConfig, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, response)
		})
		result := (invocation{
			binary: binary, apiURL: recorder.server.URL, apiKey: fixtureAPIKey, cert: certFile,
			args: []string{"events", "list", "--status", "failed", "-o", "json"},
		}).run(t)
		requireJSONResponse(t, result, response)
		requireGET(t, recorder.requests(), "/v1/events", url.Values{"status": {"failed"}})
	})
}

// extractArchive allows only the executable and the four public release documents.
func extractArchive(t *testing.T, archive string) string {
	t.Helper()
	binaryName := "mailwebhook"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	dir := t.TempDir()
	pending := map[string]bool{binaryName: true, "README.md": true, "LICENSE": true, "NOTICE": true, "THIRD_PARTY_NOTICES.md": true}
	extract := func(name string, mode os.FileMode, contents io.Reader) {
		t.Helper()
		if !pending[name] || !mode.IsRegular() {
			t.Fatalf("unexpected or repeated archive entry %q", name)
		}
		delete(pending, name)
		data, err := io.ReadAll(contents)
		if err != nil || len(data) == 0 {
			t.Fatalf("read archive entry %q: %v (%d bytes)", name, err, len(data))
		}
		if name == binaryName {
			if runtime.GOOS != "windows" && mode.Perm()&0o100 == 0 {
				t.Fatal("archived binary is missing its executable permission")
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}

	if strings.HasSuffix(archive, ".zip") {
		reader, err := zip.OpenReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		for _, file := range reader.File {
			entry, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			extract(file.Name, file.Mode(), entry)
			if err := entry.Close(); err != nil {
				t.Fatal(err)
			}
		}
	} else if strings.HasSuffix(archive, ".tar.gz") {
		file, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		compressed, err := gzip.NewReader(file)
		if err != nil {
			t.Fatal(err)
		}
		defer compressed.Close()
		reader := tar.NewReader(compressed)
		for {
			entry, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			extract(entry.Name, entry.FileInfo().Mode(), reader)
		}
	} else {
		t.Fatalf("unsupported archive %q", archive)
	}
	if len(pending) > 0 {
		t.Fatalf("archive is missing %v", pending)
	}
	return filepath.Join(dir, binaryName)
}

// archiveFixtureTLS creates a fresh CA and leaf for loopback only. Their private
// keys stay in memory and the short-lived CA is unique to this test.
func archiveFixtureTLS(t *testing.T) (*tls.Config, []byte) {
	t.Helper()
	now := time.Now()
	root := &x509.Certificate{
		Subject:   pkix.Name{CommonName: "MailWebhook archive smoke fixture"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		PermittedDNSDomainsCritical: true, PermittedDNSDomains: []string{"localhost"},
		PermittedIPRanges: []*net.IPNet{
			{IP: net.IPv4(127, 0, 0, 1).To4(), Mask: net.CIDRMask(32, 32)},
			{IP: net.IPv6loopback, Mask: net.CIDRMask(128, 128)},
		},
	}
	leaf := &x509.Certificate{
		NotBefore: root.NotBefore, NotAfter: root.NotAfter,
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	rootKey, leafKey := fixtureKey(t), fixtureKey(t)
	rootDER := issueFixtureCert(t, root, root, rootKey, rootKey)
	parent, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	leafDER := issueFixtureCert(t, leaf, parent, leafKey, rootKey)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}}}, rootDER
}

// fixtureKey returns an ephemeral ECDSA key for the archive's HTTPS fixture.
func fixtureKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// issueFixtureCert issues a test certificate with a random serial number.
func issueFixtureCert(t *testing.T, template, parent *x509.Certificate, subject, issuer *ecdsa.PrivateKey) []byte {
	t.Helper()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	template.SerialNumber = serial.Add(serial, big.NewInt(1))
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &subject.PublicKey, issuer)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// trustArchiveFixture installs the ephemeral CA only on supported disposable
// runners. Linux trusts the PEM through the subprocess environment alone.
func trustArchiveFixture(t *testing.T, rootDER []byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "archive-ca.pem")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	if err := os.WriteFile(path, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	// The stores identify certificates by thumbprint. This hash is a lookup key.
	fingerprint := fmt.Sprintf("%X", sha1.Sum(rootDER))
	switch runtime.GOOS {
	case "linux":
		return path
	case "darwin":
		const keychain = "/Library/Keychains/System.keychain"
		runTrustCommand(t, "sudo", "-n", "/usr/bin/security", "add-trusted-cert", "-d", "-r", "trustRoot", "-p", "ssl", "-k", keychain, path)
		t.Cleanup(func() {
			// Delete the fixture anchor directly. Removing admin trust settings
			// separately can open an authorization dialog on a headless runner.
			checkTrustCommand(t, "sudo", "-n", "/usr/bin/security", "delete-certificate", "-Z", fingerprint, keychain)
		})
	case "windows":
		path = filepath.Join(dir, "archive-ca.cer")
		if err := os.WriteFile(path, rootDER, 0o600); err != nil {
			t.Fatal(err)
		}
		runTrustCommand(t, "certutil.exe", "-f", "-addstore", "Root", path)
		t.Cleanup(func() { checkTrustCommand(t, "certutil.exe", "-delstore", "Root", fingerprint) })
	default:
		t.Fatalf("unsupported archive smoke platform %s", runtime.GOOS)
	}
	return ""
}

// checkTrustCommand bounds certificate store operations and reports failures.
func checkTrustCommand(t *testing.T, name string, args ...string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// An OS tool started by sudo can keep output pipes open after cancellation.
	cmd.WaitDelay = 2 * time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("%s %v: %v\n%s", name, args, err, output)
	}
	return err == nil
}

// runTrustCommand stops the test if its trust anchor cannot be installed.
func runTrustCommand(t *testing.T, name string, args ...string) {
	t.Helper()
	if !checkTrustCommand(t, name, args...) {
		t.FailNow()
	}
}
