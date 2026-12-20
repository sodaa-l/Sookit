//go:build windows

package browser

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestWindowsPipeSecurityRestrictsToCurrentUser opens the server pipe as a
// client and inspects the DACL the server set: the current user and SYSTEM are
// granted access, broad principals (Everyone, Authenticated Users, Builtin
// Users, Anonymous, Guests) are not.
func TestWindowsPipeSecurityRestrictsToCurrentUser(t *testing.T) {
	_, name := startTestServer(t, nil)
	conn, err := dialChannel(name, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	pipe, ok := conn.(*pipeConn)
	if !ok {
		t.Fatalf("connection type = %T", conn)
	}
	descriptor, err := windows.GetSecurityInfo(pipe.handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("GetSecurityInfo: %v", err)
	}
	sddl := descriptor.String()
	t.Logf("pipe DACL: %s", sddl)

	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	currentSID := user.User.Sid.String()
	granted := strings.Contains(sddl, ";;;"+currentSID+")")
	// On the built-in local Administrator account (as used by GitHub's
	// Windows runners), Windows renders the account SID with the SDDL alias
	// LA in the descriptor even though the pipe was created for that SID.
	if !granted && strings.HasSuffix(currentSID, "-500") {
		granted = strings.Contains(sddl, ";;;LA)")
	}
	if !granted {
		t.Errorf("DACL does not grant the current user %s: %s", currentSID, sddl)
	}
	if !strings.Contains(sddl, ";;;SY)") {
		t.Errorf("DACL does not include SYSTEM: %s", sddl)
	}
	for _, broad := range []string{";;;WD)", ";;;AU)", ";;;BU)", ";;;AN)", ";;;BG)", ";;;WO)"} {
		if strings.Contains(sddl, broad) {
			t.Errorf("DACL grants broad principal %s: %s", broad, sddl)
		}
	}
	if count := strings.Count(sddl, "(A;;"); count != 2 {
		t.Errorf("DACL has %d allow ACEs, want exactly current user + SYSTEM: %s", count, sddl)
	}
}
