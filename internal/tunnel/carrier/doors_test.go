package carrier

import (
	"fmt"
	"io"
	"net"
	"runtime"
	"testing"
	"time"
)

func TestADoorLeadsToLoopbackAndClosesWhenItsTunnelGoes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("127.0.0.2 is only there on Linux")
	}
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer inner.Close()
	go func() {
		for {
			c, err := inner.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "relay")
			c.Close()
		}
	}()
	port := inner.Addr().(*net.TCPAddr).Port
	door := Relay{Listen: fmt.Sprintf("127.0.0.2:%d", port), Dial: inner.Addr().String()}
	// An address of an interface that is not there yet: the engine makes it after the door opens.
	early := Relay{Listen: fmt.Sprintf("10.222.119.6:%d", port), Dial: inner.Addr().String()}

	var doors Doors
	if err := doors.Sync([]Relay{door, early}); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	c, err := net.DialTimeout("tcp", door.Listen, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(c)
	c.Close()
	if string(got) != "relay" {
		t.Fatalf("read %q through the door, want what loopback answers", got)
	}
	if err := doors.Sync(nil); err != nil {
		t.Fatal(err)
	}
	if c, err := net.DialTimeout("tcp", door.Listen, time.Second); err == nil {
		c.Close()
		t.Fatal("the door still answers after its tunnel is gone")
	}
}
