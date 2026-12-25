package ooxml

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash"
	"unicode/utf16"
)

// ErrPassword means a package cannot be opened with the password given.
var ErrPassword = errors.New("ooxml: the file has a password")

// UsualPassword is what Office itself uses for files that are only protected
// against changes, and tries on every locked file before it asks.
const UsualPassword = "VelvetSweatshop"

// Decrypt opens a locked package: the streams EncryptionInfo and
// EncryptedPackage of its compound file, as MS-OFFCRYPTO tells.
func Decrypt(info, file []byte, password string) ([]byte, error) {
	if len(info) < 8 || len(file) < 8 {
		return nil, ErrBroken
	}
	var pw []byte
	for _, u := range utf16.Encode([]rune(password)) {
		pw = binary.LittleEndian.AppendUint16(pw, u)
	}
	size := binary.LittleEndian.Uint64(file)
	file = file[8:]
	file = bytes.Clone(file[:len(file)/aes.BlockSize*aes.BlockSize])
	if size > uint64(len(file)) {
		return nil, ErrBroken
	}
	var err error
	if major, minor := binary.LittleEndian.Uint16(info), binary.LittleEndian.Uint16(info[2:]); major == 4 && minor == 4 {
		err = agile(info[8:], file, pw)
	} else if minor == 2 {
		err = standard(info[8:], file, pw)
	} else {
		return nil, ErrPassword
	}
	return file[:size], err
}

func number(n int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(n)) }

func digest(h func() hash.Hash, parts ...[]byte) []byte {
	d := h()
	for _, p := range parts {
		d.Write(p)
	}
	return d.Sum(nil)
}

func spin(h func() hash.Hash, salt, password []byte, times int) []byte {
	sum := digest(h, salt, password)
	d := h()
	var n [4]byte
	for i := range times {
		binary.LittleEndian.PutUint32(n[:], uint32(i))
		d.Reset()
		d.Write(n[:])
		d.Write(sum)
		sum = d.Sum(sum[:0])
	}
	return sum
}

// standard is the way of Office 2007: AES in ECB mode with SHA-1.
func standard(info, file, password []byte) error {
	if len(info) < 4 {
		return ErrBroken
	}
	head := int(binary.LittleEndian.Uint32(info))
	if head < 20 || head > len(info)-4-72 {
		return ErrBroken
	}
	bits, check := int(binary.LittleEndian.Uint32(info[4+16:])), info[4+head:]
	if bits != 128 && bits != 192 && bits != 256 {
		return ErrPassword
	}
	sum := digest(sha1.New, spin(sha1.New, check[4:20], password, 50_000), number(0))
	var key []byte
	for _, fill := range []byte{0x36, 0x5C} {
		pad := bytes.Repeat([]byte{fill}, 64)
		for i, b := range sum {
			pad[i] ^= b
		}
		key = append(key, digest(sha1.New, pad)...)
	}
	block, err := aes.NewCipher(key[:bits/8])
	if err != nil {
		return ErrBroken
	}
	open := func(data []byte) {
		for ; len(data) >= aes.BlockSize; data = data[aes.BlockSize:] {
			block.Decrypt(data, data)
		}
	}
	verifier, want := bytes.Clone(check[20:36]), bytes.Clone(check[40:72])
	open(verifier)
	open(want)
	if !bytes.Equal(digest(sha1.New, verifier), want[:sha1.Size]) {
		return ErrPassword
	}
	open(file)
	return nil
}

// agile is the way since Office 2010: AES in CBC mode, told in XML.
func agile(info, file, password []byte) error {
	root, err := (&File{nodes: 1000}).parse(info)
	if err != nil {
		return err
	}
	data := root.Kid("keyData")
	var lock *Node
	for _, k := range root.Kid("keyEncryptors").All("keyEncryptor") {
		if n := k.Kid("encryptedKey"); n != nil && n.Attr("spinCount") != "" {
			lock = n
		}
	}
	hashes := map[string]func() hash.Hash{"SHA1": sha1.New, "SHA256": sha256.New, "SHA384": sha512.New384, "SHA512": sha512.New}
	h, lockHash := hashes[data.Attr("hashAlgorithm")], hashes[lock.Attr("hashAlgorithm")]
	times, bits := lock.Int("spinCount", 0), lock.Int("keyBits", 0)
	if h == nil || lockHash == nil || data.Attr("cipherChaining") != "ChainingModeCBC" || times < 0 || times > 1_000_000 || bits != 128 && bits != 192 && bits != 256 {
		return ErrPassword
	}
	bin := func(n *Node, name string) []byte { b, _ := base64.StdEncoding.DecodeString(n.Attr(name)); return b }
	fit := func(b []byte, n int) []byte { // cut, or filled up as the paper says
		for len(b) < n {
			b = append(b, 0x36)
		}
		return b[:n]
	}
	open := func(key, iv, data []byte) bool {
		block, err := aes.NewCipher(key)
		if err != nil || len(data) == 0 || len(data)%aes.BlockSize != 0 {
			return false
		}
		cipher.NewCBCDecrypter(block, fit(iv, aes.BlockSize)).CryptBlocks(data, data)
		return true
	}
	salt := bin(lock, "saltValue")
	sum := spin(lockHash, salt, password, int(times))
	unlock := func(name string, step uint64) []byte {
		b := bin(lock, name)
		key := fit(digest(lockHash, sum, binary.BigEndian.AppendUint64(nil, step)), int(bits/8))
		if !open(key, bytes.Clone(salt), b) {
			return nil
		}
		return b
	}
	input, want := unlock("encryptedVerifierHashInput", 0xfea7d2763b4b9e79), unlock("encryptedVerifierHashValue", 0xd7aa0f6d3061344e)
	key := unlock("encryptedKeyValue", 0x146e0be7abacd0d6)
	if len(input) == 0 || len(want) == 0 || !bytes.HasPrefix(want, digest(lockHash, input)) {
		return ErrPassword
	}
	if keyBytes := int(data.Int("keyBits", 0) / 8); keyBytes > 0 && keyBytes < len(key) {
		key = key[:keyBytes]
	}
	salt = bin(data, "saltValue")
	const piece = 4096
	for i := 0; i*piece < len(file); i++ {
		if !open(key, digest(h, salt, number(i)), file[i*piece:min(len(file), (i+1)*piece)]) {
			return ErrBroken
		}
	}
	return nil
}
