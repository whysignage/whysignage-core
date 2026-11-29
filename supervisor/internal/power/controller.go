package power

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// PowerSchedule configures automated HDMI-CEC / DDC/CI display wake & sleep windows.
type PowerSchedule struct {
	Enabled      bool   `json:"enabled"`
	WakeHHMM     string `json:"wake_hhmm"`            // e.g. "07:30"
	SleepHHMM    string `json:"sleep_hhmm"`           // e.g. "21:00"
	DaysOfWeek   []int  `json:"days_of_week"`         // 0=Sun..6=Sat; empty means every day
	TimeMode     string `json:"time_mode,omitempty"`  // "utc" or "local" (empty evaluates now in caller location)
	DefaultInput string `json:"default_input"`        // e.g. "HDMI1"
}

// PowerState reflects the current hardware/logical display state.
type PowerState struct {
	DisplayOn      bool          `json:"display_on"`
	Input          string        `json:"input"`
	Mode           string        `json:"mode"`   // "auto" or "manual"
	Driver         string        `json:"driver"` // "cec-client", "ddcutil", "noop"
	LastChangedUTC string        `json:"last_changed_utc"`
	Schedule       PowerSchedule `json:"schedule"`
}

// Driver abstracts physical display control (HDMI-CEC, DDC/CI, or noop fallback).
type Driver interface {
	Name() string
	PowerOn(ctx context.Context, input string) error
	Standby(ctx context.Context) error
}

// CompositeDriver uses cec-client or ddcutil when present on Linux systems, falling back cleanly to noop.
type CompositeDriver struct{}

func (d CompositeDriver) Name() string {
	if _, err := exec.LookPath("cec-client"); err == nil {
		return "cec-client"
	}
	if _, err := exec.LookPath("ddcutil"); err == nil {
		return "ddcutil"
	}
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("wlopm"); err == nil {
			return "wlopm"
		}
		if _, err := exec.LookPath("xset"); err == nil {
			return "xset"
		}
	case "darwin":
		if _, err := exec.LookPath("pmset"); err == nil {
			return "pmset"
		}
	case "windows":
		if _, err := exec.LookPath("powershell"); err == nil {
			return "windows-dpms"
		}
	}
	return "noop"
}

func cecInputPhysicalAddr(input string) string {
	switch strings.ToUpper(strings.TrimSpace(input)) {
	case "HDMI2", "HDMI-2":
		return "20:00"
	case "HDMI3", "HDMI-3":
		return "30:00"
	case "HDMI4", "HDMI-4":
		return "40:00"
	default:
		return "10:00"
	}
}

func ddcInputCode(input string) string {
	switch strings.ToUpper(strings.TrimSpace(input)) {
	case "HDMI2", "HDMI-2":
		return "0x12"
	case "DP", "DP1", "DISPLAYPORT":
		return "0x0f"
	case "USB-C", "USBC":
		return "0x1b"
	default:
		return "0x11"
	}
}

func (d CompositeDriver) PowerOn(ctx context.Context, input string) error {
	if path, err := exec.LookPath("cec-client"); err == nil {
		script := "on 0\nas\n"
		if strings.TrimSpace(input) != "" {
			script = fmt.Sprintf("on 0\ntx 4F:82:%s\nas\n", cecInputPhysicalAddr(input))
		}
		cmd := exec.CommandContext(ctx, path, "-s", "-d", "1")
		cmd.Stdin = strings.NewReader(script)
		return cmd.Run()
	}
	if path, err := exec.LookPath("ddcutil"); err == nil {
		if err := exec.CommandContext(ctx, path, "setvcp", "D6", "01").Run(); err != nil {
			return err
		}
		if strings.TrimSpace(input) != "" {
			return exec.CommandContext(ctx, path, "setvcp", "60", ddcInputCode(input)).Run()
		}
		return nil
	}
	switch runtime.GOOS {
	case "linux":
		if path, err := exec.LookPath("wlopm"); err == nil {
			return exec.CommandContext(ctx, path, "--on", "*").Run()
		}
		if path, err := exec.LookPath("xset"); err == nil {
			return exec.CommandContext(ctx, path, "dpms", "force", "on").Run()
		}
	case "darwin":
		if path, err := exec.LookPath("caffeinate"); err == nil {
			return exec.CommandContext(ctx, path, "-u", "-t", "2").Run()
		}
	case "windows":
		if path, err := exec.LookPath("powershell"); err == nil {
			script := `(Add-Type -MemberDefinition '[DllImport("user32.dll")] public static extern int SendMessage(int hWnd, int hMsg, int wParam, int lParam);' -Name Win32Power -PassThru)::SendMessage(-1, 0x0112, 0xF170, -1)`
			return exec.CommandContext(ctx, path, "-NoProfile", "-Command", script).Run()
		}
	}
	return nil
}

func (d CompositeDriver) Standby(ctx context.Context) error {
	if path, err := exec.LookPath("cec-client"); err == nil {
		cmd := exec.CommandContext(ctx, path, "-s", "-d", "1")
		cmd.Stdin = strings.NewReader("standby 0\n")
		return cmd.Run()
	}
	if path, err := exec.LookPath("ddcutil"); err == nil {
		return exec.CommandContext(ctx, path, "setvcp", "D6", "04").Run()
	}
	switch runtime.GOOS {
	case "linux":
		if path, err := exec.LookPath("wlopm"); err == nil {
			return exec.CommandContext(ctx, path, "--off", "*").Run()
		}
		if path, err := exec.LookPath("xset"); err == nil {
			return exec.CommandContext(ctx, path, "dpms", "force", "standby").Run()
		}
	case "darwin":
		if path, err := exec.LookPath("pmset"); err == nil {
			return exec.CommandContext(ctx, path, "displaysleepnow").Run()
		}
	case "windows":
		if path, err := exec.LookPath("powershell"); err == nil {
			script := `(Add-Type -MemberDefinition '[DllImport("user32.dll")] public static extern int SendMessage(int hWnd, int hMsg, int wParam, int lParam);' -Name Win32Power -PassThru)::SendMessage(-1, 0x0112, 0xF170, 2)`
			return exec.CommandContext(ctx, path, "-NoProfile", "-Command", script).Run()
		}
	}
	return nil
}

// Controller manages display power state and evaluates automated schedules safely.
type Controller struct {
	mu     sync.RWMutex
	driver Driver
	state  PowerState
}

// NewController builds a power controller starting with DisplayOn=true.
func NewController(driver Driver) *Controller {
	if driver == nil {
		driver = CompositeDriver{}
	}
	return &Controller{
		driver: driver,
		state: PowerState{
			DisplayOn:      true,
			Input:          "HDMI1",
			Mode:           "auto",
			Driver:         driver.Name(),
			LastChangedUTC: time.Now().UTC().Format(time.RFC3339),
			Schedule: PowerSchedule{
				Enabled:      false,
				WakeHHMM:     "08:00",
				SleepHHMM:    "20:00",
				DaysOfWeek:   []int{1, 2, 3, 4, 5},
				DefaultInput: "HDMI1",
			},
		},
	}
}

// Status returns a snapshot of the current PowerState.
func (c *Controller) Status() PowerState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := c.state
	out.Schedule.DaysOfWeek = append([]int(nil), c.state.Schedule.DaysOfWeek...)
	return out
}

// SetPower forces the display on or into standby and switches mode to manual.
func (c *Controller) SetPower(ctx context.Context, on bool, input string) (PowerState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if input == "" {
		input = c.state.Input
		if input == "" {
			input = "HDMI1"
		}
	}
	var err error
	if on {
		err = c.driver.PowerOn(ctx, input)
	} else {
		err = c.driver.Standby(ctx)
	}
	if err != nil {
		return PowerState{}, err
	}
	c.state.DisplayOn = on
	c.state.Input = input
	c.state.Mode = "manual"
	c.state.LastChangedUTC = time.Now().UTC().Format(time.RFC3339)
	return c.state, nil
}

// UpdateSchedule replaces the automated power schedule and re-enables auto mode.
func (c *Controller) UpdateSchedule(s PowerSchedule) PowerState {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.DefaultInput == "" {
		s.DefaultInput = "HDMI1"
	}
	s.DaysOfWeek = append([]int(nil), s.DaysOfWeek...)
	c.state.Schedule = s
	c.state.Mode = "auto"
	return c.state
}

// EvaluateSchedule applies the configured wake/sleep schedule for timestamp now.
func (c *Controller) EvaluateSchedule(ctx context.Context, now time.Time) (bool, PowerState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.state.Schedule
	if !s.Enabled {
		return false, c.state, nil
	}

	shouldBeOn := isScheduledOn(s, now)
	if shouldBeOn == c.state.DisplayOn {
		return false, c.state, nil
	}

	var err error
	if shouldBeOn {
		err = c.driver.PowerOn(ctx, s.DefaultInput)
	} else {
		err = c.driver.Standby(ctx)
	}
	if err != nil {
		return false, PowerState{}, err
	}
	c.state.DisplayOn = shouldBeOn
	c.state.Input = s.DefaultInput
	c.state.Mode = "auto"
	c.state.LastChangedUTC = now.UTC().Format(time.RFC3339)
	return true, c.state, nil
}

func isScheduledOn(s PowerSchedule, now time.Time) bool {
	return EvaluatePowerScheduleInLocation(s, now, time.Local)
}

// EvaluatePowerScheduleInLocation evaluates whether a PowerSchedule expects the display ON at now,
// interpreting HH:MM & weekdays in UTC ("utc"), loc ("local"), or now's own Location ("").
func EvaluatePowerScheduleInLocation(s PowerSchedule, now time.Time, loc *time.Location) bool {
	eval := now
	switch strings.ToLower(strings.TrimSpace(s.TimeMode)) {
	case "utc":
		eval = now.UTC()
	case "local":
		if loc == nil {
			loc = time.Local
		}
		eval = now.In(loc)
	}
	if len(s.DaysOfWeek) > 0 {
		day := int(eval.Weekday())
		matched := false
		for _, d := range s.DaysOfWeek {
			if d == day {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	wakeMin, err1 := parseHHMM(s.WakeHHMM)
	sleepMin, err2 := parseHHMM(s.SleepHHMM)
	if err1 != nil || err2 != nil || wakeMin == sleepMin {
		return true
	}
	cur := eval.Hour()*60 + eval.Minute()
	if wakeMin < sleepMin {
		return cur >= wakeMin && cur < sleepMin
	}
	return cur >= wakeMin || cur < sleepMin
}

func parseHHMM(v string) (int, error) {
	var h, m int
	n, err := fmt.Sscanf(strings.TrimSpace(v), "%d:%d", &h, &m)
	if err != nil || n != 2 || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid HH:MM %q", v)
	}
	return h*60 + m, nil
}
