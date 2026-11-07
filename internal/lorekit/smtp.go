package lorekit

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	StartTLS *bool
}

func (c SMTPConfig) UseSTARTTLS() bool {
	if c.StartTLS != nil {
		return *c.StartTLS
	}
	return c.Port != 465
}
func (c SMTPConfig) ResolvedPassword() (string, error) {
	command := ""
	if strings.HasPrefix(c.Password, "eval:") {
		command = strings.TrimPrefix(c.Password, "eval:")
	} else if strings.HasPrefix(c.Password, "sh:") {
		command = strings.TrimPrefix(c.Password, "sh:")
	}
	if command == "" {
		return c.Password, nil
	}
	output, err := exec.Command("sh", "-c", command).Output()
	if err != nil {
		return "", fmt.Errorf("password command failed: %w", err)
	}
	return strings.TrimRight(string(output), "\r\n"), nil
}

// SendSMTP streams an existing RFC 2822 message. go-smtp provides explicit
// STARTTLS/implicit-TLS setup, SASL authentication, and command deadlines.
func SendSMTP(config SMTPConfig, envelopeFrom string, envelopeTo []string, raw []byte) error {
	if config.Port == 0 {
		config.Port = 587
	}
	password, err := config.ResolvedPassword()
	if err != nil {
		return err
	}
	address := fmt.Sprintf("%s:%d", config.Host, config.Port)
	tlsConfig := &tls.Config{ServerName: config.Host, MinVersion: tls.VersionTLS12}
	var client *smtp.Client
	if config.UseSTARTTLS() {
		client, err = smtp.DialStartTLS(address, tlsConfig)
	} else {
		client, err = smtp.DialTLS(address, tlsConfig)
	}
	if err != nil {
		return err
	}
	defer client.Close()
	client.CommandTimeout = 60 * time.Second
	client.SubmissionTimeout = 60 * time.Second
	if config.Username != "" {
		if err := client.Auth(sasl.NewPlainClient("", config.Username, password)); err != nil {
			return err
		}
	}
	return client.SendMail(envelopeFrom, envelopeTo, bytes.NewReader(raw))
}
