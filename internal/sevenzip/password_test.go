package sevenzip

import "testing"

func TestSampleLimit(t *testing.T) {
	for method, want := range map[string]int64{
		"LZMA2:12 7zAES:19":           fastSample,
		"LZMA:12 7zAES:19":            fastSample,
		"BZip2 7zAES:19":              fastSample,
		"Deflate 7zAES:19":            fastSample,
		"Deflate64 7zAES:19":          fastSample,
		"PPMD:o6:mem16 7zAES:19":      slowSample,
		"Copy 7zAES:19":               slowSample,
		"7zAES:19":                    0, // coder unknown
		"LZMA2:12":                    0, // not encrypted
		"Delta:4 LZMA2:12 7zAES:19":   fastSample,
		"ARM64 LZMA2:12 7zAES:19":     fastSample,
		"BCJ2 PPMD:o6:mem16 7zAES:19": slowSample,
		"ZSTD 7zAES:19":               0,
		"BCJ2 LZMA2:12 LZMA:12:lc0:lp2 LZMA:12:lc0:lp2 7zAES:19 7zAES:19 7zAES:19 7zAES:19": fastSample,

		"ZipCrypto Store":    fastSample,
		"ZipCrypto Deflate":  fastSample,
		"AES-128 Deflate64":  fastSample,
		"AES-192 BZip2":      fastSample,
		"AES-256 LZMA:eos":   fastSample,
		"AES-256 PPMd":       slowSample,
		"AES-256 xz":         0,
		"StrongCrypto Store": 0,
		"Deflate":            0,
		"":                   0,

		"v6:m0:128K AES:15:1": fastSample,
		"v6:m3:128K AES:15:3": fastSample,
		"v6:m0:128K AES:15:0": 0, // no password check value
		"v6:m0:128K AES:15:2": 0,
		"v6:m0:128K":          0,
		"m3b":                 0, // RAR4
		"m3b AES:1":           0,
	} {
		if got := sampleLimit(method); got != want {
			t.Errorf("%q: %d, want %d", method, got, want)
		}
	}
}

func TestSample(t *testing.T) {
	const lzma, copied, unknown = "LZMA2:20 7zAES:19", "Copy 7zAES:19", "ZSTD 7zAES:19"
	const rar = "v6:m3:128K AES:15:1"
	cases := []struct {
		name    string
		entries []Entry
		want    string
	}{
		{"none", []Entry{{Path: "plain", Size: 1, Method: "LZMA2:20"}, {Path: "d", Dir: true, Encrypted: true}}, ""},
		{"smallest", []Entry{
			{Path: "a", Size: 9, Encrypted: true, Method: lzma},
			{Path: "b", Size: 3, Encrypted: true, Method: lzma},
			{Path: "plain", Size: 1},
		}, "b"},
		{"empty", []Entry{{Path: "e", Encrypted: true, Method: lzma}}, ""},
		{"unknown", []Entry{{Path: "a", Size: 1, Encrypted: true, Method: unknown}, {Path: "b", Size: 9, Encrypted: true, Method: lzma}}, "b"},
		{"at limit", []Entry{{Path: "a", Size: slowSample, Encrypted: true, Method: copied}}, "a"},
		{"above limit", []Entry{{Path: "a", Size: slowSample + 1, Encrypted: true, Method: copied}}, ""},
		{"limit per method", []Entry{
			{Path: "a", Size: slowSample + 1, Encrypted: true, Method: copied},
			{Path: "b", Size: slowSample + 2, Encrypted: true, Method: lzma},
		}, "b"},
		// s is small but needs all of the big file before it
		{"solid", []Entry{
			{Path: "big", Size: 100, Encrypted: true, Method: lzma, Block: "0"},
			{Path: "s", Size: 1, Encrypted: true, Method: lzma, Block: "0"},
			{Path: "mid", Size: 50, Encrypted: true, Method: lzma, Block: "1"},
		}, "mid"},
		{"solid above limit", []Entry{
			{Path: "big", Size: fastSample + 1, Encrypted: true, Method: lzma, Block: "0"},
			{Path: "s", Size: 1, Encrypted: true, Method: lzma, Block: "0"},
		}, ""},
		{"rar solid", []Entry{
			{Path: "big", Size: 100, Encrypted: true, Method: rar},
			{Path: "s", Size: 1, Encrypted: true, Method: rar, Solid: true},
			{Path: "mid", Size: 50, Encrypted: true, Method: rar},
		}, "mid"},
	}
	for _, c := range cases {
		l := Listing{Entries: c.entries}
		if got := l.sample(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if l.Testable() != (c.want != "") {
			t.Errorf("%s: testable %v", c.name, l.Testable())
		}
	}
	if !(Listing{HeadersEncrypted: true}).Testable() {
		t.Error("encrypted headers: not testable")
	}
}
