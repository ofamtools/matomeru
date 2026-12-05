package data

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ofam.dev/ochazuke/core"
)

// Kinds and status values of the service and remote nouns
// (data/nouns/service.json, data/nouns/remote.json).
const (
	KindService = "service"
	KindRemote  = "remote"

	FieldServiceStatus    = "serviceStatus"
	FieldServiceCheckedAt = "checkedAt"

	ServiceStatusRunning = "running"
	ServiceStatusStopped = "stopped"
	ServiceStatusErrored = "errored"
)

// DefaultServiceProbeTimeout bounds one liveness dial when the caller gives
// no timeout.
const DefaultServiceProbeTimeout = 250 * time.Millisecond

// serviceLoopback is the host dialled when a service names none.
const serviceLoopback = "127.0.0.1"

// ProbeServiceLiveness reports whether a service answers now. A port is
// dialled over TCP on host (loopback when empty); with no port, the process
// is signalled with 0. probeable is false when there is neither a port nor a
// pid: nothing can be said, and the caller leaves the status as it is.
func ProbeServiceLiveness(host string, port int, pid int, timeout time.Duration) (status string, probeable bool) {
	if port <= 0 && pid <= 0 {
		return "", false
	}
	if timeout <= 0 {
		timeout = DefaultServiceProbeTimeout
	}
	if port > 0 {
		if host = strings.TrimSpace(host); host == "" {
			host = serviceLoopback
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
		if err == nil {
			_ = conn.Close()
			return ServiceStatusRunning, true
		}
		return ServiceStatusStopped, true
	}
	if err := syscall.Kill(pid, 0); err == nil || errors.Is(err, syscall.EPERM) {
		return ServiceStatusRunning, true
	}
	return ServiceStatusStopped, true
}

// ServiceCheckResult is what one liveness check found for one service.
type ServiceCheckResult struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host,omitempty"`
	Port      int    `json:"port,omitempty"`
	PID       int    `json:"pid,omitempty"`
	URL       string `json:"url,omitempty"`
	Previous  string `json:"previous"`
	Status    string `json:"status"`
	Probeable bool   `json:"probeable"`
	Changed   bool   `json:"changed"`
	CheckedAt string `json:"checkedAt,omitempty"`
}

// CheckServices probes the unarchived service records (or the one named by
// filterID) and writes what it finds: serviceStatus and checkedAt when the
// status changed, and checkedAt alone when one service was asked for by ID.
// A service with neither port nor pid is reported and left untouched. A
// service marked errored stays errored until it answers again: the probe
// only tells running from not running.
func CheckServices(s *Store, filterID string, timeout time.Duration, actor core.Actor) ([]ServiceCheckResult, error) {
	filterID = strings.TrimSpace(filterID)
	recs, err := serviceRecordsToCheck(s, filterID)
	if err != nil {
		return nil, err
	}
	results := make([]ServiceCheckResult, 0, len(recs))
	var patches []PatchInput
	for _, rec := range recs {
		r, patch := checkServiceRecord(rec, filterID != "", timeout)
		results = append(results, r)
		if patch != nil {
			patches = append(patches, *patch)
		}
	}
	if len(patches) > 0 {
		if _, err := s.PatchMany(patches, "service.check", "service liveness check", actor); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func serviceRecordsToCheck(s *Store, filterID string) ([]Record, error) {
	if filterID != "" {
		rec, err := s.Get(core.Ref{Kind: KindService, ID: filterID})
		if err != nil {
			return nil, err
		}
		return []Record{*rec}, nil
	}
	res, err := s.Query(Query{Kind: KindService})
	if err != nil {
		return nil, err
	}
	return res.Items, nil
}

func checkServiceRecord(rec Record, stampUnchanged bool, timeout time.Duration) (ServiceCheckResult, *PatchInput) {
	r := ServiceCheckResult{
		ID:        rec.ID,
		Name:      rec.Text("name"),
		Host:      rec.Text("host"),
		Port:      serviceInt(rec, "port"),
		PID:       serviceInt(rec, "pid"),
		URL:       rec.Text("url"),
		Previous:  rec.Text(FieldServiceStatus),
		CheckedAt: rec.Text(FieldServiceCheckedAt),
	}
	r.Status = r.Previous
	probed, ok := ProbeServiceLiveness(r.Host, r.Port, r.PID, timeout)
	r.Probeable = ok
	if !ok {
		return r, nil
	}
	if probed == ServiceStatusRunning || r.Previous != ServiceStatusErrored {
		r.Status = probed
	}
	r.Changed = r.Status != r.Previous
	if !r.Changed && !stampUnchanged {
		return r, nil
	}
	r.CheckedAt = time.Now().UTC().Format(TimeFormat)
	fields := map[string]any{FieldServiceCheckedAt: r.CheckedAt}
	if r.Changed {
		fields[FieldServiceStatus] = r.Status
	}
	return r, &PatchInput{Ref: rec.Ref(), Fields: fields}
}

// serviceInt reads a whole-number field however it is stored; 0 when unset.
func serviceInt(rec Record, field string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(rec.Text(field)))
	return n
}
