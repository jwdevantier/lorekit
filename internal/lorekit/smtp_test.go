package lorekit

import "testing"

func TestSMTPConfig(t *testing.T) {
	c := SMTPConfig{Password: "eval:printf 'secret\\n'"}
	password, err := c.ResolvedPassword()
	if err != nil || password != "secret" {
		t.Fatalf("%q %v", password, err)
	}
	if !c.UseSTARTTLS() {
		t.Fatal("default should use STARTTLS")
	}
	c.Port = 465
	if c.UseSTARTTLS() {
		t.Fatal("465 should use implicit TLS")
	}
	no := false
	c.StartTLS = &no
	c.Port = 587
	if c.UseSTARTTLS() {
		t.Fatal("explicit override ignored")
	}
	if _, err := (SMTPConfig{Password: "sh:false"}).ResolvedPassword(); err == nil {
		t.Fatal("failed password command accepted")
	}
}
