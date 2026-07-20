package auth

import (
	"strings"
	"testing"
)

func TestHashPasswordSaltedMD5(t *testing.T) {
	hash, err := HashPassword("admin123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "md5$") {
		t.Fatalf("expected md5$ prefix, got %q", hash)
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 3 {
		t.Fatalf("expected 3 parts, got %d: %q", len(parts), hash)
	}
	if !CheckPassword(hash, "admin123") {
		t.Fatal("password should match")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("wrong password should not match")
	}
	hash2, err := HashPassword("admin123")
	if err != nil {
		t.Fatal(err)
	}
	if hash == hash2 {
		t.Fatal("same password should get different salts")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword(""); err == nil {
		t.Fatal("empty should fail")
	}
	if err := ValidatePassword("12345"); err == nil {
		t.Fatal("short should fail")
	}
	if err := ValidatePassword("123456"); err != nil {
		t.Fatal(err)
	}
}
