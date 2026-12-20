package update

import (
	"os"
	"testing"
)

func TestSelfUpdateStatusRoundTripAndCancel(t *testing.T) {
	t.Setenv("VIDEOTOOLBOX_DATA_DIR", t.TempDir())
	if err := ClearSelfUpdateStatus(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSelfUpdateStatus(); err == nil {
		t.Fatal("expected missing status before helper starts")
	}
	if err := writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseDownloading, Percent: 42, Version: "0.2.0"}); err != nil {
		t.Fatal(err)
	}
	st, err := ReadSelfUpdateStatus()
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != SelfUpdatePhaseDownloading || st.Percent != 42 || st.Version != "0.2.0" || st.UpdatedAt == "" {
		t.Fatalf("status = %+v", st)
	}
	if err := writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseDone, Percent: 100, Version: "0.2.0"}); err != nil {
		t.Fatal(err)
	}
	st, err = ReadSelfUpdateStatus()
	if err != nil || st.Phase != SelfUpdatePhaseDone || st.Percent != 100 {
		t.Fatalf("replaced status = %+v, err=%v", st, err)
	}
	if selfUpdateCancelRequested() {
		t.Fatal("cancel marker present before request")
	}
	if err := RequestSelfUpdateCancel(); err != nil {
		t.Fatal(err)
	}
	if !selfUpdateCancelRequested() {
		t.Fatal("cancel marker missing after request")
	}
	if _, err := os.Stat(SelfUpdateCancelPath()); err != nil {
		t.Fatal(err)
	}
	if err := ClearSelfUpdateStatus(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(SelfUpdateStatusPath()); !os.IsNotExist(err) {
		t.Fatalf("status file still exists after clear: %v", err)
	}
	if _, err := os.Stat(SelfUpdateCancelPath()); !os.IsNotExist(err) {
		t.Fatalf("cancel file still exists after clear: %v", err)
	}
	if selfUpdateCancelRequested() {
		t.Fatal("cancel marker still present after clear")
	}
}
