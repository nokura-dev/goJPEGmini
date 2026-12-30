package codec

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/nokura-dev/goJPEGmini/internal/imageproc"
)

// HelperResult is the parsed response from jpegmini-helper OPTIMIZE.
type HelperResult struct {
	SizeBytes   int64
	Score       float64
	Subsampling Subsampling
	Distance    float64
	Attempts    int
	TargetMet   bool
}

// HelperProcess manages one persistent stdin/stdout jpegmini-helper process.
type HelperProcess struct {
	binary string
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	dead   bool
}

// HelperPool maintains a pool of persistent jpegmini-helper processes so
// concurrent Go workers share zero-spawn, in-memory encode+evaluate engines.
type HelperPool struct {
	binary string
	mu     sync.Mutex
	idle   []*HelperProcess
}

// NewHelperPool creates a pool backed by the given jpegmini-helper binary path.
func NewHelperPool(binary string) *HelperPool {
	return &HelperPool{binary: binary}
}

func (p *HelperPool) acquire() (*HelperProcess, error) {
	p.mu.Lock()
	if n := len(p.idle); n > 0 {
		h := p.idle[n-1]
		p.idle = p.idle[:n-1]
		p.mu.Unlock()
		return h, nil
	}
	p.mu.Unlock()

	return spawnHelper(p.binary)
}

func (p *HelperPool) release(h *HelperProcess) {
	if h == nil {
		return
	}
	h.mu.Lock()
	dead := h.dead
	h.mu.Unlock()
	if dead {
		h.Close()
		return
	}
	p.mu.Lock()
	p.idle = append(p.idle, h)
	p.mu.Unlock()
}

// Close shuts down all idle helper processes.
func (p *HelperPool) Close() {
	p.mu.Lock()
	list := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, h := range list {
		h.Close()
	}
}

func spawnHelper(binary string) (*HelperProcess, error) {
	cmd := exec.Command(binary)
	configureCmd(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("helper stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("helper stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start helper %s: %w", binary, err)
	}
	return &HelperProcess{
		binary: binary,
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReaderSize(stdout, 64*1024),
	}, nil
}

// Close terminates the helper process cleanly.
func (h *HelperProcess) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dead = true
	if h.stdin != nil {
		_, _ = io.WriteString(h.stdin, "QUIT\n")
		_ = h.stdin.Close()
		h.stdin = nil
	}
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Wait()
	}
}

func quoteArg(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' || s[i] == '"' {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (h *HelperProcess) readOptimizeResponse() (HelperResult, error) {
	line, err := h.stdout.ReadString('\n')
	if err != nil {
		h.dead = true
		return HelperResult{}, fmt.Errorf("read helper response: %w", err)
	}
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "ERR ") {
		return HelperResult{}, fmt.Errorf("helper error: %s", strings.TrimPrefix(line, "ERR "))
	}
	fields := strings.Fields(line)
	if len(fields) != 7 || fields[0] != "OK" {
		h.dead = true
		return HelperResult{}, fmt.Errorf("unexpected helper response: %q", line)
	}

	sz, err1 := strconv.ParseInt(fields[1], 10, 64)
	sc, err2 := strconv.ParseFloat(fields[2], 64)
	sub := Subsampling(fields[3])
	dist, err3 := strconv.ParseFloat(fields[4], 64)
	att, err4 := strconv.Atoi(fields[5])
	met := fields[6] == "1"
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return HelperResult{}, fmt.Errorf("malformed helper metrics: %q", line)
	}

	return HelperResult{
		SizeBytes:   sz,
		Score:       sc,
		Subsampling: sub,
		Distance:    dist,
		Attempts:    att,
		TargetMet:   met,
	}, nil
}

// Optimize executes one full in-memory reference encode+evaluate search via the pool.
func (p *HelperPool) Optimize(
	ctx context.Context,
	refPath string,
	targetScore float64,
	prefer444 bool,
	progressive int,
	maxAttempts int,
	outPath string,
) (HelperResult, error) {
	if err := ctx.Err(); err != nil {
		return HelperResult{}, err
	}
	h, err := p.acquire()
	if err != nil {
		return HelperResult{}, err
	}
	defer p.release(h)

	cmdLine := fmt.Sprintf("OPTIMIZE %s %.4f %d %d %d %s\n",
		quoteArg(refPath), targetScore, boolToInt(prefer444), progressive, maxAttempts, quoteArg(outPath))

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, err := io.WriteString(h.stdin, cmdLine); err != nil {
		h.dead = true
		return HelperResult{}, fmt.Errorf("write helper command: %w", err)
	}
	return h.readOptimizeResponse()
}

// OptimizeRaw16 sends an in-memory 16-bit NRGBA64 image directly to the helper
// over stdin (big-endian RGB), avoiding temp PPM disk writes/reads and PPM parsing.
func (p *HelperPool) OptimizeRaw16(
	ctx context.Context,
	img *image.NRGBA64,
	targetScore float64,
	prefer444 bool,
	progressive int,
	maxAttempts int,
	outPath string,
) (HelperResult, error) {
	if err := ctx.Err(); err != nil {
		return HelperResult{}, err
	}
	if img == nil {
		return HelperResult{}, fmt.Errorf("nil raw16 image")
	}
	b := img.Bounds()
	rgb := imageproc.PackNRGBA64ToRGB16BE(img)

	hProc, err := p.acquire()
	if err != nil {
		return HelperResult{}, err
	}
	defer p.release(hProc)

	cmdLine := fmt.Sprintf("OPTIMIZE_RAW %d %d %.4f %d %d %d %s\n",
		b.Dx(), b.Dy(), targetScore, boolToInt(prefer444), progressive, maxAttempts, quoteArg(outPath))

	hProc.mu.Lock()
	defer hProc.mu.Unlock()

	if _, err := io.WriteString(hProc.stdin, cmdLine); err != nil {
		hProc.dead = true
		return HelperResult{}, fmt.Errorf("write helper OPTIMIZE_RAW command: %w", err)
	}
	if _, err := hProc.stdin.Write(rgb); err != nil {
		hProc.dead = true
		return HelperResult{}, fmt.Errorf("write helper raw16 payload: %w", err)
	}
	return hProc.readOptimizeResponse()
}
