package auth

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const (
	passwordPrefix = "md5$"
	saltBytes      = 8
	minPasswordLen = 6
)

// HashPassword stores password as md5$<salt>$<md5(salt+password)>.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt, err := randomSalt()
	if err != nil {
		return "", err
	}
	sum := md5.Sum([]byte(salt + password))
	return passwordPrefix + salt + "$" + hex.EncodeToString(sum[:]), nil
}

func ValidatePassword(password string) error {
	if password == "" {
		return fmt.Errorf("密码不能为空")
	}
	if len(password) < minPasswordLen {
		return fmt.Errorf("密码至少 %d 位", minPasswordLen)
	}
	return nil
}

// CheckPassword verifies a password against a stored hash.
// Supports salted MD5 (current) and legacy bcrypt hashes.
func CheckPassword(hash, password string) bool {
	if hash == "" || password == "" {
		return false
	}
	if strings.HasPrefix(hash, passwordPrefix) {
		return checkSaltedMD5(hash, password)
	}
	// legacy bcrypt
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// NeedsRehash reports whether the stored hash should be upgraded to salted MD5.
func NeedsRehash(hash string) bool {
	return !strings.HasPrefix(hash, passwordPrefix)
}

func checkSaltedMD5(stored, password string) bool {
	parts := strings.SplitN(stored, "$", 3)
	if len(parts) != 3 || parts[0] != "md5" || parts[1] == "" || parts[2] == "" {
		return false
	}
	salt, expect := parts[1], parts[2]
	sum := md5.Sum([]byte(salt + password))
	got := hex.EncodeToString(sum[:])
	if len(got) != len(expect) {
		return false
	}
	// constant-time compare
	var v byte
	for i := 0; i < len(got); i++ {
		v |= got[i] ^ expect[i]
	}
	return v == 0
}

func randomSalt() (string, error) {
	b := make([]byte, saltBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成盐失败: %w", err)
	}
	return hex.EncodeToString(b), nil
}
