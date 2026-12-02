package runtimes

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/guilhermearpassos/database-monitoring/internal/config"
)

func TestGRPCUIDialAddr(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "ipv4 wildcard", in: "0.0.0.0:9014", want: "127.0.0.1:9014"},
		{name: "ipv6 wildcard", in: "[::]:9014", want: "[::1]:9014"},
		{name: "empty host", in: ":9014", want: "localhost:9014"},
		{name: "loopback ip", in: "127.0.0.1:9014", want: "127.0.0.1:9014"},
		{name: "hostname", in: "localhost:9014", want: "localhost:9014"},
		{name: "specific ip", in: "10.0.0.5:9014", want: "10.0.0.5:9014"},
		{name: "unparseable passthrough", in: "invalid", want: "invalid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := grpcUIDialAddr(tc.in); got != tc.want {
				t.Fatalf("grpcUIDialAddr(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func generateTestCertFiles(t *testing.T, dnsName string) (certPath, keyPath string) {
	t.Helper()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: dnsName},
		DNSNames:     []string{dnsName},
		NotBefore:    time.Now().Add(-1 * time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}

	dir := t.TempDir()
	certPath = filepath.Join(dir, "server.crt")
	keyPath = filepath.Join(dir, "server.key")

	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes}), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certPath, keyPath
}

func TestGRPCUiRuntime_StartWithTLSOnWildcardBind(t *testing.T) {
	certPath, keyPath := generateTestCertFiles(t, "sqlsights.example.com")

	serverCfg := config.GRPCServerConfig{
		Enabled: true,
		Grpc: config.GrpcConfig{
			Url:                "0.0.0.0:0",
			GrpcMessageMaxSize: 4 * 1024 * 1024,
			TLS: config.TLSConfig{
				Enabled:  true,
				CertFile: certPath,
				KeyFile:  keyPath,
			},
		},
	}

	grpcRt, err := NewGRPCServerRuntime(serverCfg, nil)
	if err != nil {
		t.Fatalf("NewGRPCServerRuntime: %v", err)
	}
	if err := grpcRt.Start(context.Background()); err != nil {
		t.Fatalf("grpc server start: %v", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = grpcRt.Stop(stopCtx)
	}()

	tcpAddr, ok := grpcRt.lis.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("expected *net.TCPAddr, got %T", grpcRt.lis.Addr())
	}

	// Pass the wildcard bind address (0.0.0.0:<port>) with TLS enabled, matching deployments.
	grpcCfgForUI := serverCfg.Grpc
	grpcCfgForUI.Url = fmt.Sprintf("0.0.0.0:%d", tcpAddr.Port)

	uiRt, err := NewGRPCUiRuntime(config.GRPCUIConfig{
		Enabled: true,
		Url:     "127.0.0.1:0",
	}, grpcCfgForUI)
	if err != nil {
		t.Fatalf("NewGRPCUiRuntime: %v", err)
	}

	startCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := uiRt.Start(startCtx); err != nil {
		t.Fatalf("grpcui start with TLS on 0.0.0.0 failed: %v", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer stopCancel()
		if err := uiRt.Stop(stopCtx); err != nil {
			t.Errorf("grpcui stop: %v", err)
		}
	}()

	if uiRt.server == nil || uiRt.cc == nil {
		t.Fatalf("expected grpcui server and client conn to be initialized")
	}
}

func TestGRPCUiRuntime_StartWithoutTLS(t *testing.T) {
	serverCfg := config.GRPCServerConfig{
		Enabled: true,
		Grpc: config.GrpcConfig{
			Url:                "0.0.0.0:0",
			GrpcMessageMaxSize: 4 * 1024 * 1024,
		},
	}

	grpcRt, err := NewGRPCServerRuntime(serverCfg, nil)
	if err != nil {
		t.Fatalf("NewGRPCServerRuntime: %v", err)
	}
	if err := grpcRt.Start(context.Background()); err != nil {
		t.Fatalf("grpc server start: %v", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = grpcRt.Stop(stopCtx)
	}()

	tcpAddr := grpcRt.lis.Addr().(*net.TCPAddr)
	grpcCfgForUI := serverCfg.Grpc
	grpcCfgForUI.Url = fmt.Sprintf("0.0.0.0:%d", tcpAddr.Port)

	// Pick a free port so we can also verify the HTTP handler serves 200 OK.
	probeLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("probe listen: %v", err)
	}
	uiAddr := probeLis.Addr().String()
	_ = probeLis.Close()

	uiRt, err := NewGRPCUiRuntime(config.GRPCUIConfig{
		Enabled: true,
		Url:     uiAddr,
	}, grpcCfgForUI)
	if err != nil {
		t.Fatalf("NewGRPCUiRuntime: %v", err)
	}

	startCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := uiRt.Start(startCtx); err != nil {
		t.Fatalf("grpcui start without TLS failed: %v", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer stopCancel()
		if err := uiRt.Stop(stopCtx); err != nil {
			t.Errorf("grpcui stop: %v", err)
		}
	}()

	resp, err := http.Get("http://" + uiAddr + "/")
	if err != nil {
		t.Fatalf("GET grpcui: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 from grpcui, got %d", resp.StatusCode)
	}
}
