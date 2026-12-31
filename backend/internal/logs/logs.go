// Package logs writes every log line to stdout and to one file per day in LOG_DIR
// (quickshare-YYYY-MM-DD.log, dates in TZ), removes old files, and reads them back for the admin.
// Message text is never logged.
package logs

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// DailyFile is an io.Writer that switches to a new file when the date changes.
type DailyFile struct {
	dir string
	loc *time.Location
	now func() time.Time

	mu   sync.Mutex
	day  string
	file *os.File
}

func NewDailyFile(dir string, loc *time.Location, now func() time.Time) (*DailyFile, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return &DailyFile{dir: dir, loc: loc, now: now}, nil
}

func (d *DailyFile) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := d.now().In(d.loc).Format("2006-01-02")
	if day != d.day || d.file == nil {
		if d.file != nil {
			d.file.Close()
		}
		f, err := os.OpenFile(filepath.Join(d.dir, "quickshare-"+day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return 0, err
		}
		d.file, d.day = f, day
	}
	return d.file.Write(p)
}

func (d *DailyFile) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file == nil {
		return nil
	}
	return d.file.Close()
}

// Level turns LOG_LEVEL (debug, info, warn, error) into a slog level.
func Level(name string) slog.Level {
	switch name {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return slog.LevelInfo
}

// New returns a logger writing text lines to stdout and to file (nil = stdout only), with times in loc,
// at level lv (which the Settings page may change while the app runs).
func New(lv *slog.LevelVar, loc *time.Location, file io.Writer) *slog.Logger {
	var out io.Writer = os.Stdout
	if file != nil {
		out = io.MultiWriter(os.Stdout, file)
	}
	return slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{
		Level: lv,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey && len(groups) == 0 {
				return slog.String(slog.TimeKey, a.Value.Time().In(loc).Format("2006-01-02T15:04:05.000Z07:00"))
			}
			return a
		},
	}))
}

var fileRE = regexp.MustCompile(`^quickshare-(\d{4}-\d{2}-\d{2})\.log$`)

// Days lists the days that have a log file, newest first.
func Days(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var days []string
	for _, e := range entries {
		if m := fileRE.FindStringSubmatch(e.Name()); m != nil {
			days = append(days, m[1])
		}
	}
	slices.Sort(days)
	slices.Reverse(days)
	return days, nil
}

// Path is the file for day ("YYYY-MM-DD"), or "" when day isn't a valid date.
func Path(dir, day string) string {
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return ""
	}
	return filepath.Join(dir, "quickshare-"+day+".log")
}

// Read returns up to limit lines of day's file, newest last, keeping only lines at level (empty =
// all) that contain query (case ignored). truncated tells whether older matching lines were dropped.
func Read(dir, day, level, query string, limit int) (lines []string, truncated bool, err error) {
	p := Path(dir, day)
	if p == "" {
		return nil, false, fmt.Errorf("bad day %q", day)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	level = strings.ToUpper(level)
	query = strings.ToLower(query)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if level != "" && !strings.Contains(line, "level="+level) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(line), query) {
			continue
		}
		lines = append(lines, line)
		if len(lines) > limit {
			lines = lines[1:]
			truncated = true
		}
	}
	return lines, truncated, sc.Err()
}

// Prune deletes log files older than keepDays.
func Prune(dir string, keepDays int, loc *time.Location, now time.Time) {
	cutoff := now.In(loc).AddDate(0, 0, -keepDays).Format("2006-01-02")
	days, err := Days(dir)
	if err != nil {
		return
	}
	for _, d := range days {
		if d < cutoff {
			os.Remove(filepath.Join(dir, "quickshare-"+d+".log"))
		}
	}
}
