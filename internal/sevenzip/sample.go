package sevenzip

import (
	"regexp"
	"strconv"
	"strings"
)

// Limits on how much may be decoded to test one password.
const (
	// wrong passwords fail at once; only the right one decodes the whole sample
	fastSample = 256 << 20
	// slow to decode, or every wrong password decodes the whole sample too
	slowSample = 16 << 20
)

// coderSample lists the compression methods (lower case, as 7z prints them)
// whose data can be used to test passwords, with the limit that applies.
// Decrypted with a wrong key, compressed data is garbage the decoder soon
// rejects; stored data ("copy") is only checked at its end.
var coderSample = map[string]int64{
	"lzma":      fastSample,
	"lzma2":     fastSample,
	"deflate":   fastSample,
	"deflate64": fastSample,
	"bzip2":     fastSample,
	"ppmd":      slowSample,
	"copy":      slowSample,
}

// filters are 7z methods that only transform data; they do not matter here.
var filters = map[string]bool{
	"bcj": true, "bcj2": true, "delta": true, "swap2": true, "swap4": true,
	"arm": true, "armt": true, "arm64": true, "ia64": true, "ppc": true, "sparc": true, "riscv": true,
}

var reRAR5 = regexp.MustCompile(`^v\d+:m\d`)

// sampleLimit returns up to which decoded size an encrypted entry with this
// method may be used to test passwords; 0 = not at all.
//
//	7z    "BCJ2 LZMA2:20 7zAES:19"  no password check, see coderSample
//	zip   "AES-256 Deflate"         the encryption has a password check
//	RAR5  "v6:m3:128K AES:15:1"     has a check if bit 0 of the last field is set
//
// Anything else (RAR4, unknown methods) is not used.
func sampleLimit(method string) int64 {
	fields := strings.Fields(strings.ToLower(method))
	if len(fields) < 2 {
		return 0
	}
	name := func(field string) string {
		n, _, _ := strings.Cut(field, ":")
		return n
	}
	first, last := fields[0], strings.Split(fields[len(fields)-1], ":")
	switch {
	case name(first) == "zipcrypto", first == "aes-128", first == "aes-192", first == "aes-256":
		coder := name(fields[1])
		if coder == "store" {
			return fastSample
		}
		return coderSample[coder]
	case reRAR5.MatchString(first):
		if len(last) == 3 && last[0] == "aes" {
			if flags, err := strconv.ParseUint(last[2], 16, 64); err == nil && flags&1 != 0 {
				return fastSample
			}
		}
		return 0
	}

	aes, limit := false, int64(0)
	for _, f := range fields {
		n := name(f)
		switch {
		case n == "7zaes":
			aes = true
		case filters[n]:
		case coderSample[n] == 0:
			return 0
		case limit == 0 || coderSample[n] < limit:
			limit = coderSample[n]
		}
	}
	if !aes {
		return 0
	}
	return limit
}

// sample returns the path of the encrypted file that takes the least decoding
// to test a password, or "" when there is none within its sampleLimit. Empty
// files do not count: they have no data to verify a password with.
func (l Listing) sample() string {
	var path string
	var best int64
	block := map[string]int64{} // decoded size of each 7z solid block so far
	var solid int64             // decoded size of the running RAR solid group
	for _, e := range l.Entries {
		if e.Dir {
			continue
		}
		// everything before it in its solid block is decoded too
		cost := e.Size
		if e.Block != "" {
			block[e.Block] += e.Size
			cost = block[e.Block]
		}
		if !e.Solid {
			solid = 0
		}
		solid += e.Size
		if e.Solid {
			cost = solid
		}
		if !e.Encrypted || e.Size == 0 || cost > sampleLimit(e.Method) {
			continue
		}
		if path == "" || cost < best {
			path, best = e.Path, cost
		}
	}
	return path
}

// Testable reports whether passwords can be tested quickly: the headers are
// encrypted (listing is the test), or there is a file to use as a sample.
func (l Listing) Testable() bool { return l.HeadersEncrypted || l.sample() != "" }
