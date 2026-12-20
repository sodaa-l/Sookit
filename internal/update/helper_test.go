package update

import (
	"fmt"
	"os"
	"testing"
)

// TestMain lets tests reuse the test binary as a fake yt-dlp/deno executable:
// when SOOKIT_UPDATE_TEST_VERSION_OUTPUT is set in the environment, the child
// process prints it and exits before running the test suite.
func TestMain(m *testing.M) {
	if v, ok := os.LookupEnv("SOOKIT_UPDATE_TEST_VERSION_OUTPUT"); ok {
		fmt.Fprint(os.Stdout, v)
		os.Exit(0)
	}
	os.Exit(m.Run())
}
