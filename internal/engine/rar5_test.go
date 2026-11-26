package engine

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// writeRAR5 writes a RAR5 archive with one stored, encrypted file (7z cannot
// create RAR archives). Without check the archive has no password check value.
func writeRAR5(t *testing.T, dir, file, password, name string, data []byte, check bool) string {
	t.Helper()
	vint := func(n int) []byte { return binary.AppendUvarint(nil, uint64(n)) }
	block := func(body ...[]byte) []byte {
		b := bytes.Join(body, nil)
		b = append(vint(len(b)), b...)
		return append(binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(b)), b...)
	}
	salt, iv := bytes.Repeat([]byte{7}, 16), bytes.Repeat([]byte{9}, aes.BlockSize)
	const log2Iter = 15
	derive := func(extra int) []byte {
		k, err := pbkdf2.Key(sha256.New, password, salt, 1<<log2Iter+extra, sha256.Size)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	enc := bytes.Join([][]byte{vint(1), vint(0), vint(0), {log2Iter}, salt, iv}, nil)
	if check {
		enc[2] = 1
		value := make([]byte, 8)
		for i, b := range derive(32) {
			value[i%8] ^= b
		}
		sum := sha256.Sum256(value)
		enc = append(append(enc, value...), sum[:4]...)
	}
	extra := append(vint(len(enc)), enc...)

	packed := append([]byte{}, data...)
	packed = append(packed, make([]byte, -len(data)&(aes.BlockSize-1))...)
	c, err := aes.NewCipher(derive(0))
	if err != nil {
		t.Fatal(err)
	}
	cipher.NewCBCEncrypter(c, iv).CryptBlocks(packed, packed)

	out := bytes.Join([][]byte{
		[]byte("Rar!\x1a\x07\x01\x00"),
		block(vint(1), vint(0), vint(0)), // main header
		block(vint(2), vint(1|2), vint(len(extra)), vint(len(packed)), // file header with extra area and data
			vint(4), vint(len(data)), vint(0x20),
			binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(data)),
			vint(0), vint(0), vint(len(name)), []byte(name), extra),
		packed,
		block(vint(5), vint(0), vint(0)), // end
	}, nil)
	arc := filepath.Join(dir, file)
	if err := os.WriteFile(arc, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return arc
}
