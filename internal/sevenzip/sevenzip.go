// Package sevenzip drives an external 7z executable.
package sevenzip

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"tidyunpack/internal/i18n"
)

// ErrPassword is returned when the archive is encrypted and the password is
// missing or wrong.
var ErrPassword = errors.New("password required or wrong")

// noPassword is passed when we have no password so 7z never blocks on a
// console prompt; unencrypted archives simply ignore it.
const noPassword = "tidy-unpack-no-password"

var (
	rePercent  = regexp.MustCompile(`^\s*(\d{1,3})%`)
	rePassword = regexp.MustCompile(`(?i)wrong password|can ?not open encrypted archive`)
	reVersion  = regexp.MustCompile(`7-Zip(?:\s*\(\w\))?\s+([\d.]+\S*)`)
)

// Version runs 7z without arguments and returns e.g. "24.08".
func Version(exe string) (string, error) {
	if exe == "" {
		return "", errors.New(i18n.T("7z path is not set"))
	}
	st, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", errors.New(i18n.T("{{.Path}} is a folder", "Path", exe))
	}
	cmd := exec.Command(exe)
	hide(cmd)
	out, _ := cmd.Output()
	m := reVersion.FindSubmatch(out)
	if m == nil {
		return "", errors.New(i18n.T("Not a recognizable 7z executable"))
	}
	return string(m[1]), nil
}

// Extract extracts archive into outDir. progress (0..100) may be nil.
// password "" means "no password known".
func Extract(ctx context.Context, exe, archivePath, outDir, password string, progress func(int)) error {
	pw := password
	if pw == "" {
		pw = noPassword
	}
	args := []string{
		"x", archivePath,
		"-o" + outDir,
		"-p" + pw,
		"-y", "-aoa",
		"-bso0", "-bsp1", "-bse2",
		"-sccUTF-8", "-scsUTF-8",
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	hide(cmd)
	cmd.Stdin = nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("Failed to start 7z"), err)
	}
	readProgress(stdout, progress)
	err = cmd.Wait()
	msg := strings.TrimSpace(stderr.String())
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if rePassword.MatchString(msg) {
			return ErrPassword
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s: %s", i18n.T("7z failed"), firstLines(msg, 6))
	}
	if progress != nil {
		progress(100)
	}
	return nil
}

// readProgress parses "-bsp1" output, which rewrites its line using
// backspaces / carriage returns.
func readProgress(r io.Reader, progress func(int)) {
	br := bufio.NewReader(r)
	var cur []byte
	last := -1
	flush := func() {
		if m := rePercent.FindSubmatch(cur); m != nil && progress != nil {
			if n, err := strconv.Atoi(string(m[1])); err == nil && n != last {
				last = n
				progress(n)
			}
		}
		cur = cur[:0]
	}
	for {
		b, err := br.ReadByte()
		if err != nil {
			flush()
			return
		}
		switch b {
		case '\b', '\r', '\n':
			if len(bytes.TrimSpace(cur)) > 0 {
				flush()
			} else {
				cur = cur[:0]
			}
		default:
			cur = append(cur, b)
		}
	}
}

func firstLines(s string, n int) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		keep = append(keep, l)
		if len(keep) == n {
			break
		}
	}
	return strings.Join(keep, "\n")
}
