package ooxml

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"
	"unicode/utf16"
)

func passwordBytes(s string) (b []byte) {
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

func ecb(key, data []byte) []byte {
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += 16 {
		block.Encrypt(out[i:], data[i:i+16])
	}
	return out
}

func cbc(key, iv, data []byte) []byte {
	block, _ := aes.NewCipher(key)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv[:16]).CryptBlocks(out, data)
	return out
}

func lockStandard(plain []byte, password string) (info, file []byte) {
	salt := bytes.Repeat([]byte{7}, 16)
	sum := digest(sha1.New, spin(sha1.New, salt, passwordBytes(password), 50_000), number(0))
	pad := bytes.Repeat([]byte{0x36}, 64)
	for i, b := range sum {
		pad[i] ^= b
	}
	key := digest(sha1.New, pad)[:16]
	verifier := []byte("0123456789abcdef")
	head := make([]byte, 32)
	binary.LittleEndian.PutUint32(head[16:], 128)
	info = append([]byte{3, 0, 2, 0, 0x24, 0, 0, 0}, number(len(head))...)
	info = append(info, head...)
	info = append(append(info, number(16)...), salt...)
	info = append(append(info, ecb(key, verifier)...), number(20)...)
	info = append(info, ecb(key, append(digest(sha1.New, verifier), make([]byte, 12)...))...)
	size := binary.LittleEndian.AppendUint64(nil, uint64(len(plain)))
	return info, append(size, ecb(key, append(bytes.Clone(plain), make([]byte, -len(plain)&15)...))...)
}

func lockAgile(plain []byte, password string) (info, file []byte) {
	salt, key := bytes.Repeat([]byte{9}, 16), bytes.Repeat([]byte{5}, 32)
	sum := spin(sha512.New, salt, passwordBytes(password), 1000)
	lock := func(step uint64, data []byte) string {
		k := digest(sha512.New, sum, binary.BigEndian.AppendUint64(nil, step))[:32]
		return base64.StdEncoding.EncodeToString(cbc(k, salt, data))
	}
	input := []byte("0123456789abcdef")
	s := base64.StdEncoding.EncodeToString(salt)
	info = append([]byte{4, 0, 4, 0, 0x40, 0, 0, 0}, fmt.Sprintf(`<encryption><keyData keyBits="256" hashAlgorithm="SHA512" cipherChaining="ChainingModeCBC" saltValue="%s"/>`+
		`<keyEncryptors><keyEncryptor><p:encryptedKey xmlns:p="p" spinCount="1000" keyBits="256" hashAlgorithm="SHA512" saltValue="%s" encryptedVerifierHashInput="%s" encryptedVerifierHashValue="%s" encryptedKeyValue="%s"/></keyEncryptor></keyEncryptors></encryption>`,
		s, s, lock(0xfea7d2763b4b9e79, input), lock(0xd7aa0f6d3061344e, digest(sha512.New, input)), lock(0x146e0be7abacd0d6, key))...)
	file = binary.LittleEndian.AppendUint64(nil, uint64(len(plain)))
	full := append(bytes.Clone(plain), make([]byte, -len(plain)&15)...)
	for i := 0; i*4096 < len(full); i++ {
		file = append(file, cbc(key, digest(sha512.New, salt, number(i)), full[i*4096:min(len(full), (i+1)*4096)])...)
	}
	return info, file
}

// A file locked with Office's own password opens, one with another does not,
// and a damaged one gives an error and no more.
func TestDecrypt(t *testing.T) {
	plain := bytes.Repeat([]byte("PK some package "), 700)[:9001]
	for name, lock := range map[string]func([]byte, string) ([]byte, []byte){"standard": lockStandard, "agile": lockAgile} {
		info, file := lock(plain, UsualPassword)
		if got, err := Decrypt(info, file, UsualPassword); err != nil || !bytes.Equal(got, plain) {
			t.Errorf("%s: %v, %d bytes", name, err, len(got))
		}
		if _, err := Decrypt(info, file, "abc"); !errors.Is(err, ErrPassword) {
			t.Errorf("%s: a wrong password gives %v", name, err)
		}
		for n := range len(info) {
			if _, err := Decrypt(info[:n], file, "abc"); err == nil {
				t.Errorf("%s: cut at %d opens", name, n)
			}
			if n%16 == 0 {
				broken := bytes.Clone(info)
				broken[n] ^= 0xFF
				Decrypt(broken, file[:n%len(file)], "abc")
			}
		}
	}
}

func TestOtherEncodings(t *testing.T) {
	for name, text := range map[string]string{
		"latin 1": "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><a>S\xe9rie</a>",
		"utf-16":  "\xff\xfe" + string(passwordBytes(`<?xml version="1.0" encoding="UTF-16"?><a>Série</a>`)),
		"utf-8":   `<?xml version="1.0" encoding="ISO-8859-1"?><a>Série</a>`,
	} {
		if n, err := (&File{nodes: 10}).parse([]byte(text)); err != nil || n.Text != "Série" {
			t.Errorf("%s: %+v, %v", name, n, err)
		}
	}
}
