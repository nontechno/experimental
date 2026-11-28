package discovery

// CPU is expressed as percent of one logical CPU; multithreaded processes may
// exceed 100%. First sightings retain the lifetime average without inventing
// an interval sample. The start tick guards against PID reuse.
func ApplyCPUInterval(current *Snapshot, previous Snapshot) {
	old := map[int]*RuntimeInfo{}
	for _, socket := range previous.Sockets {
		for _, owner := range socket.Owners {
			if owner.Process.Runtime != nil {
				old[owner.Process.PID] = owner.Process.Runtime
			}
		}
	}
	seen := map[int]bool{}
	for _, socket := range current.Sockets {
		for _, owner := range socket.Owners {
			p := owner.Process
			if seen[p.PID] {
				continue
			}
			seen[p.PID] = true
			now, before := p.Runtime, old[p.PID]
			if now != nil {
				now.CPUPercent = nil
				now.CPUSampleSeconds = 0
			}
			if now == nil || before == nil || now.ClockTicks == 0 || now.CPUSeconds == nil || before.CPUSeconds == nil || now.StartTicks != before.StartTicks {
				continue
			}
			elapsed := now.CollectedAt.Sub(before.CollectedAt).Seconds()
			if elapsed <= 0 || *now.CPUSeconds < *before.CPUSeconds {
				continue
			}
			percent := (*now.CPUSeconds - *before.CPUSeconds) / elapsed * 100
			now.CPUPercent = &percent
			now.CPUSampleSeconds = elapsed
		}
	}
}
