package deploy

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Diagnosis explains a failed deployment in plain words and, when possible, how to fix it.
type Diagnosis struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Fix is one of "port", "memory", "timeout", "env", "database" or "" when only advice can be given.
	Fix   string `json:"fix"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Listener is a TCP port a container has open.
type Listener struct {
	Port     int
	Loopback bool
}

// Symptoms is what could be observed about a failed release.
type Symptoms struct {
	Log       []string
	Listening []Listener
	OOM       bool
	Port      int
	MemoryMB  int
	// Running is true when the container was still up after the health check gave up.
	Running bool
	Timeout int
}

// parseListeners reads /proc/net/tcp and /proc/net/tcp6.
func parseListeners(table string) []Listener {
	var list []Listener
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		ip, hexPort, ok := strings.Cut(f[1], ":")
		port, err := strconv.ParseInt(hexPort, 16, 32)
		// 127.0.0.11 is Docker's own DNS server.
		if !ok || err != nil || ip == "0B00007F" {
			continue
		}
		l := Listener{Port: int(port), Loopback: ip == "0100007F" || ip == "00000000000000000000000001000000"}
		if !slices.Contains(list, l) {
			list = append(list, l)
		}
	}
	return list
}

var (
	missingEnvRe = []*regexp.Regexp{
		regexp.MustCompile(`KeyError: ['"]([A-Z][A-Z0-9_]{2,})['"]`),
		regexp.MustCompile(`Environment variable not found: ([A-Z][A-Z0-9_]{2,})`),
		regexp.MustCompile(`(?i:missing)(?i:\s+required)?(?i:\s+environment)?(?i:\s+variables?)?\s*:?\s*['"]?\b([A-Z][A-Z0-9]*_[A-Z0-9_]+)\b`),
		regexp.MustCompile(`\b([A-Z][A-Z0-9]*_[A-Z0-9_]+)\b['"]?\s+(?:environment variable\s+)?(?:is\s+)?(?:not set|not defined|missing|required|undefined|must be (?:set|provided|defined))`),
	}
	refusedRe = regexp.MustCompile(`(?i)(?:ECONNREFUSED|connection refused|could not connect|can't connect)[^\n]{0,80}?\b(5432|3306|6379)\b`)
	loggedRe  = regexp.MustCompile(`(?i)(?:listening|running|started|ready)\b[^\n]{0,60}?(?::|port )(\d{4,5})\b`)
	moduleRe  = regexp.MustCompile(`(?:Cannot find module|ModuleNotFoundError: No module named) ['"]([^'"]+)['"]`)
)

// Diagnose returns the most likely cause of a failure, or nil when nothing is recognised.
func Diagnose(s Symptoms) *Diagnosis {
	log := strings.Join(s.Log, "\n")

	if s.OOM || strings.Contains(log, "heap out of memory") {
		next := max(s.MemoryMB*2, 1024)
		return &Diagnosis{Title: "The application ran out of memory", Fix: "memory", Value: strconv.Itoa(next),
			Detail: fmt.Sprintf("It needed more than the %d MB it was given.", s.MemoryMB)}
	}
	for _, re := range missingEnvRe {
		if m := re.FindStringSubmatch(log); m != nil && !builtIn[m[1]] {
			return &Diagnosis{Title: m[1] + " is not set", Fix: "env", Name: m[1],
				Detail: "The application stopped because it needs this environment variable."}
		}
	}
	if m := refusedRe.FindStringSubmatch(log); m != nil {
		engine := map[string]string{"5432": "postgres", "3306": "mysql", "6379": "redis"}[m[1]]
		name := map[string]string{"postgres": "PostgreSQL", "mysql": "MySQL", "redis": "Redis"}[engine]
		return &Diagnosis{Title: "It cannot reach " + name, Fix: "database", Value: engine,
			Detail: "Nothing answered at the address it tried. Create a database and connect it to this application."}
	}

	if strings.Contains(log, "SET_ANY_DEFINER") {
		return &Diagnosis{Title: "The database import needs administrator rights",
			Detail: "A SQL file being loaded contains DEFINER clauses, which the application's database user may not use. Remove the DEFINER=... parts from the file, commit, and deploy again."}
	}
	// Without a started container there are no ports to talk about.
	if s.Port > 0 {
		if d := diagnosePorts(s, log); d != nil {
			return d
		}
	}
	if s.Running && len(s.Listening) == 0 && s.Timeout > 0 && s.Timeout < 600 {
		next := min(max(s.Timeout*3, 180), 600)
		return &Diagnosis{Title: "It was still starting when time ran out", Fix: "timeout", Value: strconv.Itoa(next),
			Detail: fmt.Sprintf("Nothing was listening after %d seconds. Some applications need longer to start.", s.Timeout)}
	}
	if m := moduleRe.FindStringSubmatch(log); m != nil {
		return &Diagnosis{Title: "A dependency is missing: " + m[1],
			Detail: "Add it to package.json or requirements.txt, commit, and deploy again."}
	}
	if strings.Contains(log, `Missing script: "start"`) {
		return &Diagnosis{Title: "There is no start script", Detail: `Add a "start" script to package.json that runs your server.`}
	}
	return nil
}

func diagnosePorts(s Symptoms, log string) *Diagnosis {
	open := func(port int, loopback bool) bool { return slices.Contains(s.Listening, Listener{port, loopback}) }
	if open(s.Port, true) && !open(s.Port, false) {
		return &Diagnosis{Title: "It only accepts connections from itself", Fix: "env", Name: "HOST", Value: "0.0.0.0",
			Detail: "The application listens on localhost, so no request can reach it. It must listen on 0.0.0.0."}
	}
	if !open(s.Port, false) {
		port := 0
		for _, l := range s.Listening {
			if !l.Loopback && (port == 0 || l.Port < port) {
				port = l.Port
			}
		}
		if port == 0 {
			if m := loggedRe.FindStringSubmatch(log); m != nil {
				port, _ = strconv.Atoi(m[1])
			}
		}
		if port > 0 && port != s.Port {
			return &Diagnosis{Title: fmt.Sprintf("It listens on port %d, not %d", port, s.Port), Fix: "port", Value: strconv.Itoa(port),
				Detail: "The health check and visitors are sent to the wrong port."}
		}
	}
	return nil
}
