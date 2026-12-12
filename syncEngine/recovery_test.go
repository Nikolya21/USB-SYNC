package syncEngine

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A separate process exits with no defers. The test runner reopens everything.
func TestInterruptedProcess(t *testing.T) {
	type state struct {
		Paths Paths
		Plan  *PreparedSync
	}
	if path := os.Getenv("USB_SYNC_TEST_CRASH_FIXTURE"); path != "" {
		var s state
		must(t, json.Unmarshal([]byte(read(t, path)), &s))
		check := func() error {
			base, err := LoadBaseManifest(s.Paths.Base)
			if err != nil {
				return err
			}
			usb, err := LoadManifest(filepath.Join(s.Paths.USB, ManifestFileName))
			if err != nil {
				return err
			}
			file, err := os.ReadFile(filepath.Join(s.Paths.USB, "a"))
			if err != nil {
				return err
			}
			switch os.Getenv("USB_SYNC_TEST_CRASH_PHASE") {
			case "data":
				if string(file) == "new" {
					os.Exit(81)
				}
			case "published":
				if usb.Revision == 9 {
					os.Exit(81)
				}
			default:
				if base.Revision == 9 {
					os.Exit(81)
				}
			}
			return nil
		}
		_, err := Apply(t.Context(), s.Paths, s.Plan, true, check)
		t.Fatal("crash point missed", err)
	}
	for _, mode := range []string{"data", "published", "base", "committed", "edited", "wrong-token"} {
		t.Run(mode, func(t *testing.T) {
			p, plan := mixed(t)
			fixture := filepath.Join(t.TempDir(), "state.json")
			b, err := json.Marshal(state{p, plan})
			must(t, err)
			must(t, os.WriteFile(fixture, b, 0600))
			cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedProcess$")
			cmd.Env = append(os.Environ(), "USB_SYNC_TEST_CRASH_FIXTURE="+fixture, "USB_SYNC_TEST_CRASH_PHASE="+mode)
			output, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState.ExitCode() != 81 {
				t.Fatal(err, string(output))
			}
			if !errors.Is(p.Check(), ErrRecovery) || !p.CanRecover() {
				t.Fatal("missing recovery barrier")
			}
			if mode == "committed" {
				// Emulate termination just after the durable commit mark.
				path := filepath.Join(filepath.Dir(p.Base), workDir, "intent.json")
				var in intent
				must(t, json.Unmarshal([]byte(read(t, path)), &in))
				in.Phase = finished
				data, err := json.Marshal(in)
				must(t, err)
				must(t, os.WriteFile(path, data, 0600))
			}
			if mode == "edited" || mode == "wrong-token" {
				if mode == "edited" {
					put(t, p.Local, "b", "external edit")
				} else {
					put(t, p.USB, workDir+"/owner", "another device")
				}
				if !errors.Is(Recover(t.Context(), p, nil), ErrRecovery) {
					t.Fatal("unsafe automatic recovery")
				}
				if mode == "edited" {
					expect(t, p.Local, "b", "external edit")
				}
				expect(t, p.USB, "a", "new")
				expect(t, p.USB, workDir+"/old-0", "old")
				if !p.CanRecover() {
					t.Fatal("recovery state was lost")
				}
				return
			}
			// The USB log is untrusted. Recovery runs only from the computer's own record.
			put(t, p.USB, workDir+"/journal.json", "invalid")
			denied := errors.New("changed USB")
			if !errors.Is(Recover(t.Context(), p, func() error { return denied }), denied) {
				t.Fatal("guard ignored")
			}
			must(t, Recover(t.Context(), p, nil))
			clean(t, p)
			must(t, p.Check())
			if mode == "committed" {
				expect(t, p.Local, "b", "new")
				expect(t, p.USB, "a", "new")
				if mustBase(t, p.Base).Revision != 9 {
					t.Fatal("commit discarded")
				}
				return
			}
			expect(t, p.Local, "b", "old")
			expect(t, p.USB, "a", "old")
			expect(t, p.Local, "goneB", "old")
			expect(t, p.USB, "goneA", "old")
			if mustBase(t, p.Base).Revision != 7 || mustBase(t, filepath.Join(p.USB, ManifestFileName)).Revision != 8 {
				t.Fatal("missing prior state")
			}
			execute(t, p, plan, 9)
		})
	}
}

func TestInterruptedStaging(t *testing.T) {
	p, _ := mixed(t)
	id := "first-test-transaction"
	in := intent{ID: id, Phase: staging, Publish: true}
	data, err := json.Marshal(in)
	must(t, err)
	put(t, filepath.Dir(p.Base), workDir+"/intent.json", string(data))
	put(t, p.Local, workDir+"/owner", id)
	put(t, p.Local, workDir+"/new-0", "partial")
	put(t, p.USB, workDir+"/owner", id)
	put(t, p.USB, workDir+"/new-1", "partial")
	must(t, Recover(t.Context(), p, nil))
	clean(t, p)
	expect(t, p.USB, "a", "old")
	expect(t, p.Local, "b", "old")
}
