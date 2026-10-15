package agents

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// swarmFixturePSDelay delays only selected own-process identity observations.
// Shell receipts prove successful sleep/ps completion and requested duration;
// only calibration and the caller's aggregate acquisition clock are monotonic.
type swarmFixturePSDelay struct {
	delay      time.Duration
	trace      string
	marker     string
	wrapper    string
	psHash     [32]byte
	sleepHash  [32]byte
	calibrated bool
}

func swarmFixtureInstallPSDelay(t *testing.T, home string, delay time.Duration) *swarmFixturePSDelay {
	t.Helper()
	if delay <= 0 || !filepath.IsAbs(home) || os.Getenv("COMMANDEM_SWARM_FIXTURE_HOME") != home {
		t.Fatal("instrument_invalid: delay fixture requires positive duration and selected private home")
	}
	for _, path := range []string{home, filepath.Join(home, "tools")} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatal("instrument_invalid: identity fixture root/tools must be real private directories")
		}
	}
	w := &swarmFixturePSDelay{
		delay:   delay,
		trace:   filepath.Join(home, "fixture-ps-delay.trace"),
		marker:  filepath.Join(home, "fixture-ps-delay.armed"),
		wrapper: filepath.Join(home, "tools", "ps"),
	}
	w.psHash = swarmFixturePSFileHash(t, "/bin/ps")
	w.sleepHash = swarmFixturePSFileHash(t, "/bin/sleep")
	nanoseconds := strconv.FormatInt(int64(delay), 10)
	sleepArgument := fmt.Sprintf("%d.%09d", int64(delay/time.Second), int64(delay%time.Second))
	body := "#!/bin/sh\numask 077\n" +
		"receipt=" + swarmFixturePSQuote(w.trace) + "\n" +
		"armed=" + swarmFixturePSQuote(w.marker) + "\n" +
		"invalid() { printf '%s\\n' 'invalid' >> \"$receipt\"; exit 98; }\n" +
		"if [ \"$#\" -ne 4 ] || [ \"$1\" != '-p' ] || [ \"$2\" != '" + strconv.Itoa(os.Getpid()) + "' ] || [ \"$3\" != '-o' ] || [ \"$4\" != 'lstart=' ]; then invalid; fi\n" +
		"if [ -e \"$armed\" ]; then\n" +
		"  printf '%s\\n' 'begin delay_ns=" + nanoseconds + "' >> \"$receipt\" || exit 98\n" +
		"  /bin/sleep " + sleepArgument + " 2>/dev/null || invalid\n" +
		"  /bin/ps \"$@\" 2>/dev/null || invalid\n" +
		"  printf '%s\\n' 'end delay_ns=" + nanoseconds + " sleep_ok=true ps_ok=true' >> \"$receipt\" || exit 98\n" +
		"else\n" +
		"  /bin/ps \"$@\" 2>/dev/null || invalid\n" +
		"fi\n"
	swarmFixturePSCreate(t, w.trace, nil, 0o600)
	swarmFixturePSCreate(t, w.wrapper, []byte(body), 0o700)
	selected, err := exec.LookPath("ps")
	if err != nil || filepath.Clean(selected) != w.wrapper {
		t.Fatal("instrument_invalid: selected identity executable is not the private wrapper")
	}
	t.Cleanup(func() {
		if err := os.Remove(w.marker); err != nil && !os.IsNotExist(err) {
			t.Error("instrument_invalid: identity delay marker cleanup failed")
		}
	})
	return w
}

// Calibrate runs unarmed wrapper/direct equivalence, then one armed real query.
// It leaves the instrument disarmed with empty receipts; setup calls do not
// become part of the later selected acquisition's delivery count.
func (w *swarmFixturePSDelay) Calibrate(t *testing.T) {
	t.Helper()
	if w.calibrated {
		t.Fatal("instrument_invalid: identity delay was calibrated more than once")
	}
	w.requirePins(t)
	w.Disarm(t)
	w.clear(t)
	raw, err := exec.Command("/bin/ps", "-p", strconv.Itoa(os.Getpid()), "-o", "lstart=").Output()
	identity := strings.TrimSpace(string(raw))
	if err != nil || identity == "" || ProcLstart(os.Getpid()) != identity {
		t.Fatal("instrument_invalid: unarmed wrapper changed or lost actual own-process identity")
	}
	if begins, ends := w.Counts(t); begins != 0 || ends != 0 {
		t.Fatal("instrument_invalid: unarmed calibration unexpectedly delivered delay")
	}
	swarmFixturePSCreate(t, w.marker, nil, 0o600)
	began := time.Now()
	got := ProcLstart(os.Getpid())
	elapsed := time.Since(began)
	w.Disarm(t)
	begins, ends := w.Counts(t)
	if got != identity || begins != 1 || ends != 1 || elapsed < w.delay {
		t.Fatalf("instrument_invalid: armed calibration identity_match=%t begins=%d ends=%d elapsed_ns=%d requested_ns=%d", got == identity, begins, ends, elapsed.Nanoseconds(), w.delay.Nanoseconds())
	}
	t.Logf("identity_delay_calibration own_pid_match=true argv_match=true begins=1 ends=1 elapsed_ns=%d requested_ns=%d", elapsed.Nanoseconds(), w.delay.Nanoseconds())
	w.requirePins(t)
	w.clear(t)
	w.calibrated = true
}

// Arm clears receipts before creating the private marker. Call only after the
// required real holders have been established and their identities verified.
func (w *swarmFixturePSDelay) Arm(t *testing.T) {
	t.Helper()
	if !w.calibrated {
		t.Fatal("instrument_invalid: identity delay armed before calibration")
	}
	w.requirePins(t)
	if _, err := os.Lstat(w.marker); !os.IsNotExist(err) {
		t.Fatal("instrument_invalid: identity delay is already armed or marker inspection failed")
	}
	w.clear(t)
	swarmFixturePSCreate(t, w.marker, nil, 0o600)
}

// Disarm before post-verdict ledger reads or holder release; those observations
// still use real ps but must not inflate the selected acquisition's counts.
func (w *swarmFixturePSDelay) Disarm(t *testing.T) {
	t.Helper()
	if err := os.Remove(w.marker); err != nil && !os.IsNotExist(err) {
		t.Fatal("instrument_invalid: identity delay disarm failed")
	}
}

// Counts is a terminal delivery check, not an in-flight sampling API. Every
// selected identity call must have returned before it is used. Invalid, partial
// or contradictory records fail the instrument without echoing their contents.
func (w *swarmFixturePSDelay) Counts(t *testing.T) (begins, ends int) {
	t.Helper()
	w.requirePins(t)
	raw, err := os.ReadFile(w.trace)
	if err != nil || (len(raw) != 0 && raw[len(raw)-1] != '\n') {
		t.Fatal("instrument_invalid: identity delivery receipt missing or partial")
	}
	if len(raw) == 0 {
		return 0, 0
	}
	nanoseconds := strconv.FormatInt(int64(w.delay), 10)
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		switch line {
		case "begin delay_ns=" + nanoseconds:
			if begins != ends {
				t.Fatal("instrument_invalid: overlapping or incomplete identity delivery")
			}
			begins++
		case "end delay_ns=" + nanoseconds + " sleep_ok=true ps_ok=true":
			if begins != ends+1 {
				t.Fatal("instrument_invalid: identity completion without matching begin")
			}
			ends++
		default:
			t.Fatal("instrument_invalid: rejected identity request or failed pinned helper")
		}
	}
	if begins != ends {
		t.Fatal("instrument_invalid: selected identity delivery did not finish")
	}
	return begins, ends
}

func (w *swarmFixturePSDelay) clear(t *testing.T) {
	t.Helper()
	info, err := os.Lstat(w.trace)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("instrument_invalid: identity receipt is not a private regular file")
	}
	if err := os.WriteFile(w.trace, nil, 0o600); err != nil {
		t.Fatal("instrument_invalid: identity receipt reset failed")
	}
}

func (w *swarmFixturePSDelay) requirePins(t *testing.T) {
	t.Helper()
	if swarmFixturePSFileHash(t, "/bin/ps") != w.psHash || swarmFixturePSFileHash(t, "/bin/sleep") != w.sleepHash {
		t.Fatal("instrument_invalid: pinned identity/sleep executable changed")
	}
}

func swarmFixturePSFileHash(t *testing.T, path string) [32]byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("instrument_invalid: pinned identity/sleep executable could not be read")
	}
	return sha256.Sum256(raw)
}

func swarmFixturePSCreate(t *testing.T, path string, body []byte, mode os.FileMode) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		t.Fatal("instrument_invalid: private identity fixture file already exists or cannot be created")
	}
	_, writeErr := file.Write(body)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatal("instrument_invalid: private identity fixture write failed")
	}
}

func swarmFixturePSQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
