package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed cacert.pem
var embeddedCACerts []byte

func detectAndroidDNS() []string {
	var servers []string
	seen := map[string]bool{}
	add := func(ip string) {
		ip = strings.TrimSpace(ip)
		if ip == "" || seen[ip] {
			return
		}
		if net.ParseIP(ip) != nil {
			seen[ip] = true
			servers = append(servers, ip)
		}
	}
	for _, prop := range []string{"net.dns1", "net.dns2", "dhcp.wlan0.dns1", "dhcp.eth0.dns1"} {
		out, err := exec.Command("/system/bin/getprop", prop).Output()
		if err == nil {
			add(string(out))
		}
	}
	add("1.1.1.1")
	add("8.8.8.8")
	return servers
}

func configureAndroidNetworking() *http.Client {
	dnsServers := detectAndroidDNS()

	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			var lastErr error
			for _, srv := range dnsServers {
				target := net.JoinHostPort(srv, "53")
				conn, err := dialer.DialContext(ctx, "udp", target)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
	net.DefaultResolver = resolver
	dialer.Resolver = resolver

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(embeddedCACerts)

	// Also opportunistically load Android system CA certs if readable
	if entries, err := os.ReadDir("/system/etc/security/cacerts"); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if data, err := os.ReadFile(filepath.Join("/system/etc/security/cacerts", e.Name())); err == nil {
				pool.AppendCertsFromPEM(data)
			}
		}
	}

	tr := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSClientConfig:       &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   0, // Allow large downloads with streaming progress
	}
}

func getLocalIPv4s() []string {
	var ips []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			v4 := ip.To4()
			if v4 != nil {
				ips = append(ips, v4.String())
			}
		}
	}
	return ips
}
