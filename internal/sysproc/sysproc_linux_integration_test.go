//go:build integration && linux

package sysproc_test

import (
	"bytes"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"

	"obor/internal/sysproc"
)

// A child that exited and is not reaped yet is a zombie: signal 0 still reaches it, and Alive counts it as ended.
func TestAliveZombieEnded(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	defer cmd.Wait()
	stat := "/proc/" + strconv.Itoa(pid) + "/stat"
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(stat)
		if err != nil {
			t.Fatalf("precondition: the unreaped child's stat: %v", err)
		}
		if i := bytes.LastIndexByte(b, ')'); i >= 0 && i+2 < len(b) && b[i+2] == 'Z' {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("precondition: the child is no zombie after 5 s: %q", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("precondition: signal 0 to the zombie = %v, want nil", err)
	}
	if sysproc.Alive(pid) {
		t.Errorf("Alive(%d) = true for a zombie, want false", pid)
	}
	if !sysproc.Alive(os.Getpid()) {
		t.Error("Alive(this test) = false, want true")
	}
}
