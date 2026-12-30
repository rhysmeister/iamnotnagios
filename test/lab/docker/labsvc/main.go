// Command labsvc is a stand-in network service for the IANN test lab. The
// lab's containers run it under the names of real daemons (nginx, postgres,
// redis-server…) by way of symlinks, so the host wizard sees realistic
// listening ports and process names without installing those daemons on
// twenty distributions.
//
//	labsvc http   ADDR        HTTP, 200 on every path (/metrics looks like an exporter)
//	labsvc https  ADDR        the same over TLS with a fresh self-signed certificate
//	labsvc silent ADDR        accepts connections and never answers (databases, brokers)
//	labsvc banner ADDR TEXT   sends TEXT first, like SMTP or FTP
//
// It uses only the standard library, so the lab's Dockerfile builds it
// without the IANN module.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: labsvc http|https|silent|banner ADDR [TEXT]")
		os.Exit(2)
	}
	name := filepath.Base(os.Args[0])
	proto, addr := os.Args[1], os.Args[2]
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	log.Printf("%s: %s on %s", name, proto, addr)
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "# HELP lab_up Always 1.\n# TYPE lab_up gauge\nlab_up{service=%q} 1\n", name)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", name)
		fmt.Fprintf(w, "ok %s\n", name)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	switch proto {
	case "http":
		log.Fatal(srv.Serve(ln))
	case "https":
		cert, err := selfSigned(name)
		if err != nil {
			log.Fatal(err)
		}
		log.Fatal(srv.Serve(tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}})))
	case "silent", "banner":
		banner := ""
		if proto == "banner" && len(os.Args) > 3 {
			banner = os.Args[3] + "\r\n"
		}
		for {
			c, err := ln.Accept()
			if err != nil {
				log.Fatal(err)
			}
			go hold(c, banner)
		}
	default:
		log.Fatalf("unknown protocol %q", proto)
	}
}

// hold keeps a connection open for up to a minute, reading and discarding.
func hold(c net.Conn, banner string) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(time.Minute))
	if banner != "" {
		_, _ = c.Write([]byte(banner))
	}
	buf := make([]byte, 4096)
	for {
		if _, err := c.Read(buf); err != nil {
			return
		}
	}
}

func selfSigned(name string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	host, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: host, Organization: []string{"IANN lab " + name}},
		DNSNames:     []string{host, "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(90 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
