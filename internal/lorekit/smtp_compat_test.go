package lorekit

import (
	"reflect"
	"testing"
)

func TestSMTPConfigParity(t *testing.T) {
	defaults := SMTPConfig{}
	if defaults.Host != "" || defaults.Port != 0 || defaults.Username != "" || defaults.Password != "" || defaults.StartTLS != nil || !defaults.UseSTARTTLS() {
		t.Fatalf("%#v", defaults)
	}
	yes := true
	explicit := SMTPConfig{Host: "smtp.example.com", Port: 2525, StartTLS: &yes}
	if explicit.Port != 2525 || !explicit.UseSTARTTLS() {
		t.Fatalf("%#v", explicit)
	}
	for port, want := range map[int]bool{25: true, 465: false, 587: true, 2525: true} {
		if got := (SMTPConfig{Port: port}).UseSTARTTLS(); got != want {
			t.Errorf("port %d: %v", port, got)
		}
	}
}

func TestSMTPPasswordParity(t *testing.T) {
	for _, test := range []struct{ name, password, want string }{
		{"password_literal", "secret", "secret"},
		{"password_eval_prefix", "eval:printf secret", "secret"},
		{"password_sh_prefix", "sh:printf secret", "secret"},
		{"password_eval_trims_trailing_newline", "eval:printf 'secret\n\n'", "secret"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := (SMTPConfig{Password: test.password}).ResolvedPassword()
			if err != nil || got != test.want {
				t.Fatalf("%q %v", got, err)
			}
		})
	}
	if _, err := (SMTPConfig{Password: "eval:false"}).ResolvedPassword(); err == nil {
		t.Fatal("failed password command accepted")
	}
}

func TestSMTPAddressParity(t *testing.T) {
	from, to, err := Envelope(Mail{From: "Sender <sender@example.com>", To: "Alice <alice@example.com>, bob@example.com", Cc: "Carol <carol@example.com>, alice@example.com", Bcc: "dave@example.com"})
	if err != nil || from != "sender@example.com" || !reflect.DeepEqual(to, []string{"alice@example.com", "bob@example.com", "carol@example.com", "dave@example.com"}) {
		t.Fatalf("%q %v %v", from, to, err)
	}
	if _, _, err := Envelope(Mail{From: "not an address", To: "bad"}); err == nil {
		t.Fatal("invalid address accepted")
	}
}
