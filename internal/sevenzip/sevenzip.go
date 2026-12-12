// Package sevenzip drives an external 7z executable.
package sevenzip

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tidyunpack/internal/appinfo"
	"tidyunpack/internal/i18n"
)

// ErrPassword is returned when the archive is encrypted and the password is
// missing or wrong.
var ErrPassword = errors.New("password required or wrong")

// ErrPasswordOrData is an ErrPassword that a damaged archive causes as well:
// 7z decoded an encrypted entry and the result failed the CRC or data check
// ("CRC Failed in encrypted file. Wrong password?"). Formats without a
// password check value (7z AES, RAR4) cannot tell the two apart.
var ErrPasswordOrData = fmt.Errorf("%w, or the data is damaged", ErrPassword)

// noPassword is passed when we have no password so 7z never blocks on a
// console prompt; unencrypted archives simply ignore it.
const noPassword = appinfo.ID + "-no-password"

var (
	rePercent  = regexp.MustCompile(`^\s*(\d{1,3})%`)
	rePassword = regexp.MustCompile(`(?i)wrong password|can ?not open encrypted archive`)
	// the CRC / data errors of encrypted entries: wrong password or damaged data
	rePasswordOrData = regexp.MustCompile(`(?i)(?:crc failed|data error) in encrypted file\. wrong password\?`)
	reVersion        = regexp.MustCompile(`7-Zip(?:\s*\(\w\))?\s+([\d.]+\S*)`)
)

// versionTimeout bounds the check: a program that does not exit on its own
// (e.g. the 7-Zip GUI 7zFM.exe) must not block whoever waits for it.
const versionTimeout = time.Second

// Version runs 7z without arguments and returns e.g. "24.08". It gives up
// after versionTimeout, or when ctx is done.
func Version(ctx context.Context, exe string) (string, error) {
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
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	hide(cmd)
	// a child that inherited the output pipe must not keep Output waiting
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if m := reVersion.FindSubmatch(out); m != nil {
		slog.Debug("7z version", "exe", exe, "version", string(m[1]))
		return string(m[1]), nil
	}
	slog.Debug("7z version check failed", "exe", exe, "err", err, "ctxErr", ctx.Err())
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", errors.New(i18n.T("Timed out waiting for the output of 7z; select the console program 7z.exe, not 7zFM.exe or 7zG.exe"))
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil && !errors.As(err, &exit):
		return "", fmt.Errorf("%s: %w", i18n.T("Failed to start 7z"), err)
	}
	return "", errors.New(i18n.T("Not a recognizable 7z executable"))
}

// Find looks for a usable 7z: the candidates of Detect in order, the first
// one Version accepts. When there is none, the error says why each
// candidate was rejected.
func Find(ctx context.Context) (d Detection, version string, err error) {
	cands := Detect()
	if len(cands) == 0 {
		slog.Warn("7z detection: no candidate found")
		return Detection{}, "", errors.New(i18n.T("7-Zip was not found in PATH, the registry or the default install location."))
	}
	var why []string
	for _, c := range cands {
		v, err := Version(ctx, c.Path)
		if err == nil {
			slog.Info("7z detected", "path", c.Path, "source", c.Source, "version", v)
			return c, v, nil
		}
		if ctx.Err() != nil {
			return Detection{}, "", ctx.Err()
		}
		slog.Info("7z candidate rejected", "path", c.Path, "source", c.Source, "err", err)
		why = append(why, fmt.Sprintf("%s (%s): %v", c.Path, i18n.T(c.Source), err))
	}
	slog.Warn("7z detection: no usable candidate", "candidates", len(cands))
	return Detection{}, "", errors.New(i18n.T("No usable 7-Zip was found:") + "\n" + strings.Join(why, "\n"))
}

// Extract extracts archive into outDir. progress (0..100) may be nil.
// password "" means "no password known".
func Extract(ctx context.Context, exe, archivePath, outDir, password string, progress func(int)) error {
	args := []string{
		"x", archivePath,
		"-o" + outDir,
		"-p" + pw(password),
		"-y", "-aoa",
		"-bso0", "-bsp1", "-bse2",
		"-sccUTF-8", "-scsUTF-8",
	}
	slog.Debug("7z extract", "exe", exe, "args", logArgs(args), "withPassword", password != "")
	start := time.Now()
	cmd := exec.CommandContext(ctx, exe, args...)
	hide(cmd)
	cmd.Stdin = nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		slog.Error("7z extract: cannot create the output pipe", "err", err)
		return err
	}
	if err := cmd.Start(); err != nil {
		slog.Error("7z extract: cannot start 7z", "exe", exe, "err", err)
		return fmt.Errorf("%s: %w", i18n.T("Failed to start 7z"), err)
	}
	readProgress(stdout, progress)
	if err := cmd.Wait(); err != nil {
		cerr := cmdError(ctx, err, stderr.String())
		switch {
		case ctx.Err() != nil:
			slog.Info("7z extract canceled", "archive", archivePath)
		case errors.Is(cerr, ErrPassword):
			slog.Info("7z extract: password missing or wrong", "archive", archivePath, "maybeDamaged", errors.Is(cerr, ErrPasswordOrData))
		default:
			slog.Warn("7z extract failed", "archive", archivePath, "exitErr", err, "stderr", firstLines(stderr.String(), 20))
		}
		return cerr
	}
	slog.Debug("7z extract done", "archive", archivePath, "duration", time.Since(start).Round(time.Millisecond))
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
