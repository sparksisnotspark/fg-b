package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"fg-b/internal/browser"
	"fg-b/locales"
)

func TestArrangeDialogOpenAndValidation(t *testing.T) {
	a := newTestApp()
	a.SetExec(func(f func()) { f() })
	a.tab.Set(0)
	a.envs.Set([]envRow{
		{RecordID: 10, ProfileName: "env-ten"},
		{RecordID: 11, ProfileName: "env-eleven"},
	})
	a.envCheckSignal(10).Set(true)

	tt := ui.NewTester(a.view, 1120, 900)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText(locales.ArrButton()) {
		t.Fatalf("arrange batch button missing in selection toolbar: %v", tt.Texts())
	}
	if err := tt.Click(locales.ArrButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.showArrangeDialog.Peek() {
		t.Fatal("arrange dialog should be open after clicking batch arrange")
	}
	if !tt.HasText(locales.ArrTitle()) || !tt.HasText(locales.ArrModeAutoGrid()) {
		t.Fatalf("arrange dialog content missing: %v", tt.Texts())
	}
	// Auto-grid mode hides custom size fields (check label style text too).
	// Switch to custom grid mode and test validation.
	a.arrMode.Set(browser.WinLayoutGrid)
	tt.Frame()
	if !tt.HasText(locales.ArrCols()) {
		t.Fatalf("custom grid fields should be visible in grid mode: %v", tt.Texts())
	}

	// No running target: error message shown, dialog stays open.
	if err := tt.Click(locales.ArrStart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.showArrangeDialog.Peek() || a.arrError.Peek() != locales.ArrNoRunning() {
		t.Fatalf("expected no-running error, open=%v err=%q", a.showArrangeDialog.Peek(), a.arrError.Peek())
	}

	// Register a fake running process with a non-existent OS PID so validation
	// and completion paths run without touching any real window.
	a.procs.Set(10, &fakePIDProc{pid: 99999})
	a.arrW.Set("not-a-number")
	if err := tt.Click(locales.ArrStart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.arrError.Peek() != locales.ArrInvalidValue() || !a.showArrangeDialog.Peek() {
		t.Fatalf("expected invalid-value error, err=%q", a.arrError.Peek())
	}

	// Valid params with non-existent PID completes cleanly and closes dialog.
	a.arrW.Set("600")
	if err := tt.Click(locales.ArrStart()); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		tt.Frame()
		if !a.showArrangeDialog.Peek() {
			break
		}
	}
	if a.showArrangeDialog.Peek() {
		t.Fatalf("dialog should close after apply completes: err=%q", a.arrError.Peek())
	}
}
