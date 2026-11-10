package lorekit

import "testing"

func TestSMTPConfig(t *testing.T) {
	c := SMTPConfig{}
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
}
