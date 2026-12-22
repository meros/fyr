package learn

// V0.services-not-jobs (decision 0036 (D)): a service's memory is reserved
// from its learned peak, a decaying max with a 48 h half-life, for as long as
// it runs. internal/services finds the services and reads what they hold; this
// is what it learns from that.

import (
	"encoding/json"
	"math"
	"time"
)

// ServicePeaksKey is where the peaks are kept in the store's KV table.
const ServicePeaksKey = "service-peaks"

// serviceHalfLife is how fast a service's learned peak decays (Autopilot's 48 h).
const serviceHalfLife = 48 * time.Hour

type servicePeak struct {
	Peak float64   `json:"peak"`
	At   time.Time `json:"at"`
}

// ServicePeaks is each service class's learned peak. It does not lock: its
// owner (services.Services) holds its own lock around every call.
type ServicePeaks struct {
	peaks map[string]servicePeak // class → decaying max
	dirty bool
}

// Load reads the peaks kept at ServicePeaksKey; "" or a bad value starts
// empty, as before.
func (p *ServicePeaks) Load(raw string) {
	p.peaks = map[string]servicePeak{}
	if raw != "" {
		json.Unmarshal([]byte(raw), &p.peaks)
	}
}

// Learn folds a service's memory now into its class's decaying max and
// returns the reservation.
func (p *ServicePeaks) Learn(class string, cur uint64, now time.Time) uint64 {
	if p.peaks == nil {
		p.peaks = map[string]servicePeak{}
	}
	pk := p.peaks[class]
	decayed := pk.Peak
	if !pk.At.IsZero() {
		decayed *= math.Pow(0.5, now.Sub(pk.At).Hours()/serviceHalfLife.Hours())
	}
	v := max(float64(cur), decayed)
	if v != pk.Peak {
		p.dirty = true
	}
	p.peaks[class] = servicePeak{Peak: v, At: now}
	return uint64(v)
}

// Dirty says a peak changed since the last Marshal.
func (p *ServicePeaks) Dirty() bool { return p.dirty }

// Marshal is the peaks to keep at ServicePeaksKey; it clears Dirty.
func (p *ServicePeaks) Marshal() []byte {
	raw, _ := json.Marshal(p.peaks)
	p.dirty = false
	return raw
}
