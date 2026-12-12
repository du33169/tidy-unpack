package sevenzip

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"slices"
	"sync"
	"sync/atomic"
)

// errNoMatch is returned by test when the entry filter matched nothing; 7z
// itself reports success then, whatever the password.
var errNoMatch = errors.New("no matching entry")

// findSlot serializes FindPassword calls (extraction and previews), so
// maxConcurrency bounds the 7z processes of all of them together.
var findSlot = make(chan struct{}, 1)

// Listing is what can be seen of an archive without a password.
type Listing struct {
	Entries          []Entry
	HeadersEncrypted bool // not even the names can be read; Entries is empty
}

// Probe lists the archive without a password. Encrypted headers are not an
// error.
func Probe(ctx context.Context, exe, archivePath string) (Listing, error) {
	entries, err := List(ctx, exe, archivePath, "")
	if errors.Is(err, ErrPassword) {
		return Listing{HeadersEncrypted: true}, nil
	}
	return Listing{Entries: entries}, err
}

// NeedsPassword reports whether extracting everything takes a password.
func (l Listing) NeedsPassword() bool {
	return l.HeadersEncrypted ||
		slices.ContainsFunc(l.Entries, func(e Entry) bool { return e.Encrypted && !e.Dir })
}

// FindPassword returns the first of passwords found to open the encrypted
// archive, trying up to maxConcurrency at a time, each in its own 7z process.
// It returns ErrPassword when none works, or when l, the archive's listing, is
// not Testable; ErrPasswordOrData when some attempt failed that way. When some attempt failed for another reason (a damaged
// archive, 7z failing), that error is returned instead: a wrong password is
// then not known for sure.
func FindPassword(ctx context.Context, exe, archivePath string, l Listing, passwords []string, maxConcurrency int) (string, error) {
	if len(passwords) == 0 || !l.Testable() {
		return "", ErrPassword
	}
	select {
	case findSlot <- struct{}{}:
		defer func() { <-findSlot }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	// With encrypted headers listing needs the password, so listing is the
	// test; otherwise something has to be decoded.
	entry := l.sample()
	slog.Debug("password book: trying", "archive", archivePath, "passwords", len(passwords),
		"concurrency", maxConcurrency, "headersEncrypted", l.HeadersEncrypted, "sample", entry)
	try := func(ctx context.Context, password string) error {
		if l.HeadersEncrypted {
			_, err := List(ctx, exe, archivePath, password)
			return err
		}
		return test(ctx, exe, archivePath, password, entry)
	}

	tryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg     sync.WaitGroup
		next   atomic.Int64
		once   sync.Once
		found  string
		ok     bool
		mu     sync.Mutex
		other  error       // the first failure that is not a wrong password
		orData atomic.Bool // some failure may also be damaged data
	)
	for range min(max(maxConcurrency, 1), len(passwords)) {
		wg.Go(func() {
			for tryCtx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(passwords) {
					return
				}
				err := try(tryCtx, passwords[i])
				switch {
				case err == nil:
					once.Do(func() { found, ok = passwords[i], true })
					cancel() // stop the other attempts
				case errors.Is(err, ErrPasswordOrData):
					orData.Store(true)
				case !errors.Is(err, ErrPassword) && tryCtx.Err() == nil:
					mu.Lock()
					if other == nil {
						other = err
					}
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	switch {
	case ok:
		slog.Info("password book: a password works", "archive", archivePath, "tried", min(int(next.Load()), len(passwords)), "of", len(passwords))
		return found, nil
	case ctx.Err() != nil:
		slog.Debug("password book: canceled", "archive", archivePath)
		return "", ctx.Err()
	case other != nil:
		slog.Warn("password book: passwords could not be tested", "archive", archivePath, "err", other)
		return "", other
	case orData.Load():
		slog.Info("password book: no password works, or the data is damaged", "archive", archivePath, "tried", len(passwords))
		return "", ErrPasswordOrData
	}
	slog.Info("password book: no password works", "archive", archivePath, "tried", len(passwords))
	return "", ErrPassword
}

// test decodes and verifies one entry without writing files ("7z t").
func test(ctx context.Context, exe, archivePath, password, entry string) error {
	args := []string{
		"t", archivePath,
		"-p" + pw(password),
		"-y",
		"-bso1", "-bsp0", "-bse2",
		"-sccUTF-8", "-scsUTF-8",
		"-spd", "-i!" + entry, // -spd: no wildcards in names
	}
	slog.Debug("7z test", "exe", exe, "args", logArgs(args))
	cmd := exec.CommandContext(ctx, exe, args...)
	hide(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return cmdError(ctx, err, stderr.String())
	}
	if bytes.Contains(out, []byte("No files to process")) {
		return errNoMatch
	}
	return nil
}
