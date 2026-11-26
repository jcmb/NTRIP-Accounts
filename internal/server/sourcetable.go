package server

import (
	"fmt"
	"strings"

	"github.com/gkirk/NTRIP-Accounts/internal/config"
	"github.com/gkirk/NTRIP-Accounts/internal/store"
	ntrip "github.com/peinser/go-ntrip"
)

const unmonitoredMisc = "Not monitored"

func isSourcetablePath(path string) bool {
	if path == "" || path == "/" {
		return true
	}
	return strings.HasPrefix(path, "/?")
}

// buildCASLine creates the caster (CAS) record for this account's listen port.
func buildCASLine(port int, version string) string {
	ident := fmt.Sprintf("JCMBsoft 3rd Party %s", strings.TrimSpace(version))
	return fmt.Sprintf("CAS;%s;%d;%s;%s;1;%s;0.0;0.0;%s;%d;",
		config.CASHost,
		port,
		ident,
		config.CASOperator,
		config.CASCountry,
		config.CASFallbackHost,
		config.CASFallbackPort,
	)
}

// buildSourcetable creates an NTRIP sourcetable with a CAS record plus stored STR lines.
// Streams without a saved password get Misc set to indicate they are not monitored.
func buildSourcetable(port int, version string, mps []store.Mountpoint) string {
	lines := []string{buildCASLine(port, version)}
	for _, m := range mps {
		line := strLineForSourcetable(m)
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	lines = append(lines, "ENDSOURCETABLE")
	return strings.Join(lines, "\r\n") + "\r\n"
}

func strLineForSourcetable(m store.Mountpoint) string {
	line := strings.TrimRight(strings.TrimSpace(m.STRLine), "\r\n")
	if line == "" {
		return ""
	}
	if !strings.HasPrefix(line, "STR;") {
		line = "STR;" + line
	}
	if !mountpointMonitored(m) {
		line = setSTRMisc(line, unmonitoredMisc)
	}
	return line
}

func mountpointMonitored(m store.Mountpoint) bool {
	return m.Password != ""
}

// setSTRMisc sets field 18 (Misc) on an STR record, padding fields if needed.
func setSTRMisc(strLine, misc string) string {
	parts := strings.Split(strLine, ";")
	for len(parts) < 19 {
		parts = append(parts, "")
	}
	parts[18] = misc
	// Keep a trailing empty field if the original line ended with ';' and we only
	// have exactly 19 fields — NTRIP STR lines often end with a final semicolon.
	out := strings.Join(parts[:19], ";")
	if strings.HasSuffix(strLine, ";") && !strings.HasSuffix(out, ";") {
		out += ";"
	}
	return out
}

func mountpointsFromStreams(streams []ntrip.StreamEntry) []store.Mountpoint {
	out := make([]store.Mountpoint, 0, len(streams))
	for _, st := range streams {
		line := strings.TrimSpace(st.Raw)
		if line == "" {
			continue
		}
		out = append(out, store.Mountpoint{
			Mountpoint: st.Mountpoint,
			STRLine:    line,
			Up:         true,
		})
	}
	return out
}
