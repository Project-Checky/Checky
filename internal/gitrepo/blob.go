package gitrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
)

// maxBlob is far more than a source file or a document has. Git packs a file of zeros a thousandfold, so without a limit
// a small repository could fill the memory.
const maxBlob = 50 << 20

// BlobReader reads blobs through one long-lived "git cat-file --batch" process, which starts with the first read. It
// is safe for concurrent use, but reads one blob at a time: give each worker of a pool its own.
type BlobReader struct {
	repo  *Repo
	limit int64 // for the size of a blob

	mu      sync.Mutex
	process *batchProcess // nil: not running
}

type batchProcess struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

// NewBlobReader returns a reader with a process of its own. Close it after use.
func (r *Repo) NewBlobReader() *BlobReader {
	return &BlobReader{repo: r, limit: maxBlob}
}

// Read returns the content of an object: a blob hash or "commit:path". The error is ErrNotFound when the clone does
// not hold it, and ErrTooLarge for more than 50 MiB.
func (b *BlobReader) Read(ctx context.Context, object string) ([]byte, error) {
	if strings.Contains(object, "\n") { // the process reads one name per line
		return nil, fmt.Errorf("%q: %w", object, ErrNotFound)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", object, context.Cause(ctx))
	}
	if b.process == nil {
		process, err := b.repo.startBatch()
		if err != nil {
			return nil, err
		}
		b.process = process
	}
	process := b.process
	stop := context.AfterFunc(ctx, func() { _ = process.cmd.Process.Kill() }) // ends a read that hangs
	data, err := process.read(object, b.limit)
	interrupted := !stop()
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrTooLarge) {
		if interrupted {
			b.discard()
		}
		return data, err
	}
	b.discard() // the process ended or is out of step
	if interrupted {
		err = context.Cause(ctx)
	}
	return nil, fmt.Errorf("read %s: %w", object, err)
}

// Close ends the process. A later read starts another.
func (b *BlobReader) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.process == nil {
		return nil
	}
	process := b.process
	b.process = nil
	if err := errors.Join(process.in.Close(), process.cmd.Wait()); err != nil {
		return fmt.Errorf("end git cat-file: %w", err)
	}
	return nil
}

func (b *BlobReader) discard() {
	_ = b.process.cmd.Process.Kill() // it may have ended already
	_ = b.process.cmd.Wait()         // only collects the process, its end is known
	b.process = nil
}

func (r *Repo) startBatch() (*batchProcess, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	cmd := exec.Command("git", "-C", r.path, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("start git cat-file: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("start git cat-file: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start git cat-file: %w", err)
	}
	return &batchProcess{cmd: cmd, in: in, out: bufio.NewReaderSize(out, 1<<16)}, nil
}

func (p *batchProcess) read(object string, limit int64) ([]byte, error) {
	if _, err := io.WriteString(p.in, object+"\n"); err != nil {
		return nil, err
	}
	header, err := p.out.ReadString('\n')
	if err != nil {
		return nil, err
	}
	// "<hash> <type> <size>", or "<name> missing" and "<name> ambiguous", where the name may hold blanks
	fields := strings.Fields(header)
	if strings.HasSuffix(header, " missing\n") || strings.HasSuffix(header, " ambiguous\n") || len(fields) != 3 {
		return nil, fmt.Errorf("%s: %w", object, ErrNotFound)
	}
	size, err := parseSize(fields[2])
	if err != nil {
		return nil, err
	}
	if size > limit {
		if _, err := io.CopyN(io.Discard, p.out, size+1); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s with %d bytes: %w", object, size, ErrTooLarge)
	}
	data := make([]byte, size+1) // a line feed follows the content
	if _, err := io.ReadFull(p.out, data); err != nil {
		return nil, err
	}
	return data[:size:size], nil
}

func parseSize(text string) (int64, error) {
	size, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("size of a blob: %w", err)
	}
	return size, nil
}

// Blob returns the content of one blob.
func (r *Repo) Blob(ctx context.Context, blob string) ([]byte, error) {
	return r.blobs.Read(ctx, blob)
}

// File returns the content of a file at a commit.
func (r *Repo) File(ctx context.Context, commit, path string) ([]byte, error) {
	return r.blobs.Read(ctx, commit+":"+path)
}

// FileText is File decoded by Text.
func (r *Repo) FileText(ctx context.Context, commit, path string) (string, error) {
	data, err := r.File(ctx, commit, path)
	return Text(data), err
}

// Exists reports whether a commit holds the path.
func (r *Repo) Exists(ctx context.Context, commit, path string) (bool, error) {
	_, err := r.File(ctx, commit, path)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if errors.Is(err, ErrTooLarge) {
		return true, nil
	}
	return err == nil, err
}

// namesParent reports whether a commit states a parent, also one the clone does not hold.
func (r *Repo) namesParent(ctx context.Context, commit string) (bool, error) {
	data, err := r.Blob(ctx, commit)
	header, _, _ := bytes.Cut(data, []byte("\n\n"))
	return bytes.Contains(header, []byte("\nparent ")), err
}
