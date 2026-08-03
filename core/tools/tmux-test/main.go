// tmux-test probes the pipe-pane → FIFO → Go reader mechanic before any of
// it is wired into the real server. Run on the VPS: go run ./tools/tmux-test/
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"time"
)

const (
	session = "tmux-test"
	fifo    = "/tmp/res-remote-test.fifo"
)

func run(name string, args ...string) {
	if err := exec.Command(name, args...).Run(); err != nil {
		log.Fatalf("%s %v: %v", name, args, err)
	}
}

func main() {
	// Clean slate from any previous run.
	exec.Command("tmux", "kill-session", "-t", session).Run()
	os.Remove(fifo)
	defer exec.Command("tmux", "kill-session", "-t", session).Run()
	defer os.Remove(fifo)

	run("tmux", "new-session", "-d", "-s", session)
	run("mkfifo", fifo)

	// Open FIFO for reading in a goroutine — blocks until the write end opens.
	type openResult struct {
		f   *os.File
		err error
	}
	openCh := make(chan openResult, 1)
	go func() {
		f, err := os.Open(fifo)
		openCh <- openResult{f, err}
	}()

	// pipe-pane launches `cat >> fifo`, which opens the write end and unblocks
	// the goroutine above.
	run("tmux", "pipe-pane", "-t", session, "-O", "cat >> "+fifo)

	res := <-openCh
	if res.err != nil {
		log.Fatal(res.err)
	}
	defer res.f.Close()

	// Send a deterministic sequence to the session.
	run("tmux", "send-keys", "-t", session,
		`for i in $(seq 5); do echo "line $i"; sleep 0.3; done`, "Enter")

	// Drain FIFO output, printing raw bytes (ANSI codes included) for up to 8s.
	fmt.Println("--- capturing ---")
	done := time.After(8 * time.Second)
	rcvCh := make(chan []byte, 64)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := res.f.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				rcvCh <- chunk
			}
			if err != nil {
				if err != io.EOF {
					log.Printf("read: %v", err)
				}
				close(rcvCh)
				return
			}
		}
	}()

	for {
		select {
		case chunk, ok := <-rcvCh:
			if !ok {
				fmt.Println("--- EOF ---")
				return
			}
			os.Stdout.Write(chunk)
		case <-done:
			fmt.Println("\n--- timeout, killing session ---")
			return
		}
	}
}
