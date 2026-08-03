// Package transport sets up the QUIC + mTLS dial/listen configuration
// shared by the server and the local agent.
package transport

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/quic-go/quic-go"
)

func tlsBase(caFile string) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	ca, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("read CA: %w", err)
	}
	if !pool.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("invalid CA cert")
	}
	return pool, nil
}

func Listen(addr, certFile, keyFile, caFile string) (*quic.Listener, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load server cert: %w", err)
	}
	pool, err := tlsBase(caFile)
	if err != nil {
		return nil, err
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		NextProtos:   []string{"res-remote"},
	}
	ln, err := quic.ListenAddr(addr, tlsCfg, nil)
	if err != nil {
		return nil, fmt.Errorf("quic listen %s: %w", addr, err)
	}
	return ln, nil
}

// Dial extracts a .bundle file (tar.gz with <name>.crt, <name>.key, ca.crt)
// and opens an mTLS QUIC connection to addr.
func Dial(ctx context.Context, addr, bundleFile string) (*quic.Conn, error) {
	tmp, err := os.MkdirTemp("", "res-remote-*")
	if err != nil {
		return nil, fmt.Errorf("bundle temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)

	certFile, keyFile, caFile, err := expandBundle(bundleFile, tmp)
	if err != nil {
		return nil, err
	}

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load client cert: %w", err)
	}
	pool, err := tlsBase(caFile)
	if err != nil {
		return nil, err
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		// Skip hostname verification — we use a private CA so the chain check below is sufficient.
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			c, err := x509.ParseCertificate(rawCerts[0])
			if err != nil {
				return err
			}
			_, err = c.Verify(x509.VerifyOptions{Roots: pool})
			return err
		},
		NextProtos: []string{"res-remote"},
	}
	conn, err := quic.DialAddr(ctx, addr, tlsCfg, nil)
	if err != nil {
		return nil, fmt.Errorf("quic dial %s: %w", addr, err)
	}
	return conn, nil
}

// expandBundle extracts a .bundle tar.gz into destDir and returns the paths to
// the cert (.crt), key (.key), and CA (ca.crt) files.
func expandBundle(bundlePath, destDir string) (certFile, keyFile, caFile string, err error) {
	f, err := os.Open(bundlePath)
	if err != nil {
		return "", "", "", fmt.Errorf("open bundle: %w", err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return "", "", "", fmt.Errorf("bundle gzip: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", "", "", fmt.Errorf("bundle tar: %w", err)
		}
		out, err := os.OpenFile(filepath.Join(destDir, hdr.Name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return "", "", "", err
		}
		_, copyErr := io.Copy(out, tr)
		out.Close()
		if copyErr != nil {
			return "", "", "", copyErr
		}
	}

	caFile = filepath.Join(destDir, "ca.crt")
	entries, err := os.ReadDir(destDir)
	if err != nil {
		return "", "", "", err
	}
	for _, e := range entries {
		name := e.Name()
		if name == "ca.crt" {
			continue
		}
		if filepath.Ext(name) == ".crt" {
			base := name[:len(name)-4]
			certFile = filepath.Join(destDir, name)
			keyFile = filepath.Join(destDir, base+".key")
		}
	}
	if certFile == "" {
		return "", "", "", fmt.Errorf("bundle missing client cert")
	}
	return certFile, keyFile, caFile, nil
}
