package apikey

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewKeyRoundTrip(t *testing.T) {
	key, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if len(key.Plain) != Length || !strings.HasPrefix(key.Plain, Prefix) || !Valid(key.Plain) {
		t.Fatalf("key = %q", key.Plain)
	}
	if !strings.HasPrefix(key.Plain, key.Display) || len(key.Display) != len(Prefix)+8 {
		t.Fatalf("display = %q", key.Display)
	}
	if !bytes.Equal(Hash(key.Plain), key.Hash) || len(key.Hash) != 32 {
		t.Fatal("hash mismatch")
	}
	other, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if other.Plain == key.Plain {
		t.Fatal("keys repeat")
	}
}

func TestFromHeader(t *testing.T) {
	key, _ := New()
	cases := []struct {
		header         string
		present, valid bool
	}{
		{"", false, false},
		{"Bearer " + key.Plain, true, true},
		{"bearer  " + key.Plain + " ", true, true},
		{"Basic abc", true, false},
		{"Bearer bra_123", true, false},
		{"Bearer " + strings.ToUpper(key.Plain), true, false},
		{key.Plain, true, false},
	}
	for _, c := range cases {
		plain, present, ok := FromHeader(c.header)
		if present != c.present || ok != c.valid || (ok && plain != key.Plain) {
			t.Errorf("FromHeader(%q) = %q %v %v", c.header, plain, present, ok)
		}
	}
}
