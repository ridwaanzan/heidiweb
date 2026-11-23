package tunnel

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"database-manager/internal/models"

	"golang.org/x/crypto/ssh"
)

// Forwarder manages an active SSH local port-forwarding tunnel.
type Forwarder struct {
	client    *ssh.Client
	listener  net.Listener
	localAddr string
	localHost string
	localPort int
	closeOnce sync.Once
	closed    chan struct{}
}

// StartPortForward opens an SSH connection and forwards a local ephemeral TCP port to remoteHost:remotePort.
func StartPortForward(sshCfg models.SSHConfig, remoteHost string, remotePort int) (*Forwarder, error) {
	if !sshCfg.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(sshCfg.Host) == "" {
		return nil, errors.New("SSH host is required when SSH tunnel is enabled")
	}
	sshPort := sshCfg.Port
	if sshPort <= 0 {
		sshPort = 22
	}

	var authMethods []ssh.AuthMethod
	if sshCfg.AuthMethod == "key" || strings.TrimSpace(sshCfg.PrivateKey) != "" {
		var signer ssh.Signer
		var err error
		keyBytes := []byte(sshCfg.PrivateKey)
		if sshCfg.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(sshCfg.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(keyBytes)
		}
		if err != nil {
			return nil, fmt.Errorf("parse SSH private key: %w", err)
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if sshCfg.Password != "" {
		authMethods = append(authMethods, ssh.Password(sshCfg.Password))
	}
	if len(authMethods) == 0 {
		return nil, errors.New("SSH tunnel requires either password or private key authentication")
	}

	clientConfig := &ssh.ClientConfig{
		User:            sshCfg.User,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}

	sshAddr := fmt.Sprintf("%s:%d", sshCfg.Host, sshPort)
	client, err := ssh.Dial("tcp", sshAddr, clientConfig)
	if err != nil {
		return nil, fmt.Errorf("dial SSH bastion %s: %w", sshAddr, err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("open local tunnel listener: %w", err)
	}

	tcpAddr := listener.Addr().(*net.TCPAddr)
	f := &Forwarder{
		client:    client,
		listener:  listener,
		localAddr: listener.Addr().String(),
		localHost: "127.0.0.1",
		localPort: tcpAddr.Port,
		closed:    make(chan struct{}),
	}

	targetAddr := fmt.Sprintf("%s:%d", remoteHost, remotePort)
	go f.acceptLoop(targetAddr)

	return f, nil
}

func (f *Forwarder) acceptLoop(targetAddr string) {
	for {
		localConn, err := f.listener.Accept()
		if err != nil {
			select {
			case <-f.closed:
				return
			default:
				continue
			}
		}
		go func(lconn net.Conn) {
			defer lconn.Close()
			rconn, err := f.client.Dial("tcp", targetAddr)
			if err != nil {
				return
			}
			defer rconn.Close()

			done := make(chan struct{}, 2)
			go func() {
				_, _ = io.Copy(rconn, lconn)
				done <- struct{}{}
			}()
			go func() {
				_, _ = io.Copy(lconn, rconn)
				done <- struct{}{}
			}()
			<-done
		}(localConn)
	}
}

// LocalHost returns 127.0.0.1 when forwarding is active.
func (f *Forwarder) LocalHost() string {
	return f.localHost
}

// LocalPort returns the ephemeral local TCP port forwarded to the remote DB.
func (f *Forwarder) LocalPort() int {
	return f.localPort
}

// Close stops the local port listener and closes the SSH client connection.
func (f *Forwarder) Close() error {
	if f == nil {
		return nil
	}
	var err error
	f.closeOnce.Do(func() {
		close(f.closed)
		if f.listener != nil {
			_ = f.listener.Close()
		}
		if f.client != nil {
			err = f.client.Close()
		}
	})
	return err
}

// BuildTLSConfig constructs a *tls.Config from models.SSLConfig.
func BuildTLSConfig(sslCfg models.SSLConfig, serverName string) (*tls.Config, error) {
	if !sslCfg.Enabled {
		return nil, nil
	}
	tlsCfg := &tls.Config{
		InsecureSkipVerify: sslCfg.SkipVerify || sslCfg.Mode == "require",
		ServerName:         serverName,
	}
	if strings.TrimSpace(sslCfg.CACert) != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(sslCfg.CACert)) {
			return nil, errors.New("failed to parse CA certificate PEM")
		}
		tlsCfg.RootCAs = pool
	}
	if strings.TrimSpace(sslCfg.ClientCert) != "" && strings.TrimSpace(sslCfg.ClientKey) != "" {
		cert, err := tls.X509KeyPair([]byte(sslCfg.ClientCert), []byte(sslCfg.ClientKey))
		if err != nil {
			return nil, fmt.Errorf("parse client certificate/key pair: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	return tlsCfg, nil
}
