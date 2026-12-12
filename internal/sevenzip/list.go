package sevenzip

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"tidyunpack/internal/i18n"
)

// Entry is one item of an archive listing.
type Entry struct {
	Path      string // with '\' or '/' separators as 7z prints them
	Dir       bool
	Size      int64
	Encrypted bool
	Method    string // e.g. "LZMA2:20 7zAES:19"
	Block     string // solid block (7z format), "" = none
	Solid     bool   // decoding it needs the entries before it (RAR)
}

// List lists the archive without extracting it ("7z l -slt").
func List(ctx context.Context, exe, archivePath, password string) ([]Entry, error) {
	args := []string{"l", "-slt", "-ba", "-p" + pw(password), "-sccUTF-8", "-scsUTF-8", archivePath}
	slog.Debug("7z list", "exe", exe, "args", logArgs(args), "withPassword", password != "")
	cmd := exec.CommandContext(ctx, exe, args...)
	hide(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		err = cmdError(ctx, err, stderr.String())
		slog.Debug("7z list failed", "archive", archivePath, "err", err)
		return nil, err
	}
	entries := parseListing(bytes.NewReader(out))
	slog.Debug("7z list done", "archive", archivePath, "entries", len(entries))
	return entries, nil
}

func pw(p string) string {
	if p == "" {
		return noPassword
	}
	return p
}

// logArgs returns a copy of 7z arguments fit for the log: the password
// switch is masked.
func logArgs(args []string) []string {
	out := slices.Clone(args)
	for i, a := range out {
		if strings.HasPrefix(a, "-p") {
			out[i] = "-p***"
		}
	}
	return out
}

func cmdError(ctx context.Context, err error, stderr string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	msg := strings.TrimSpace(stderr)
	if rePassword.MatchString(rePasswordOrData.ReplaceAllString(msg, "")) {
		return ErrPassword
	}
	if rePasswordOrData.MatchString(msg) {
		return ErrPasswordOrData
	}
	if msg == "" {
		msg = err.Error()
	}
	return fmt.Errorf("%s: %s", i18n.T("7z failed"), firstLines(msg, 6))
}

// parseListing parses "-slt -ba" output: blocks of "Key = Value" lines
// separated by blank lines, one block per entry.
func parseListing(r io.Reader) []Entry {
	var entries []Entry
	var cur map[string]string
	flush := func() {
		if cur == nil {
			return
		}
		if p := cur["Path"]; p != "" {
			e := Entry{
				Path:      p,
				Encrypted: cur["Encrypted"] == "+",
				Method:    cur["Method"],
				Block:     cur["Block"],
				Solid:     cur["Solid"] == "+",
			}
			attr, _, _ := strings.Cut(cur["Attributes"], " ")
			e.Dir = cur["Folder"] == "+" || strings.Contains(attr, "D")
			e.Size, _ = strconv.ParseInt(cur["Size"], 10, 64)
			entries = append(entries, e)
		}
		cur = nil
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		k, v, ok := strings.Cut(line, " = ")
		if !ok {
			k, v, ok = strings.Cut(line, " =")
		}
		if !ok {
			continue
		}
		if cur == nil {
			cur = map[string]string{}
		}
		cur[k] = v
	}
	flush()
	return entries
}
