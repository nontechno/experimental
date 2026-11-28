package discovery

import (
	"encoding/json"
	"fmt"
)

// Snapshot JSON v2 stores each application inventory once, including for the
// private worker protocol. Public Go values still expose shared Owner.Process
// pointers. Decoding older expanded snapshots remains supported.
type snapshotFields Snapshot
type socketFields Socket
type ownerReference struct {
	PID int   `json:"pid"`
	FDs []int `json:"fds"`
}
type socketJSON struct {
	socketFields
	Owners []ownerReference `json:"owners"`
}
type snapshotJSON struct {
	snapshotFields
	SchemaVersion int              `json:"schema_version"`
	Sockets       []socketJSON     `json:"sockets"`
	Processes     map[int]*Process `json:"processes"`
}

func (s Snapshot) MarshalJSON() ([]byte, error) {
	wire := snapshotJSON{snapshotFields: snapshotFields(s), SchemaVersion: 2, Processes: map[int]*Process{}}
	if s.Sockets != nil {
		wire.Sockets = make([]socketJSON, len(s.Sockets))
	}
	for i, socket := range s.Sockets {
		entry := socketJSON{socketFields: socketFields(socket)}
		if socket.Owners != nil {
			entry.Owners = make([]ownerReference, len(socket.Owners))
		}
		for j, owner := range socket.Owners {
			p := owner.Process
			if p == nil {
				return nil, fmt.Errorf("socket owner has no process")
			}
			entry.Owners[j] = ownerReference{p.PID, owner.FDs}
			if _, exists := wire.Processes[p.PID]; exists {
				continue
			}
			process := *p
			// Resource sockets are inventory records, not further ownership edges.
			if p.Sockets != nil {
				process.Sockets = append([]ProcessSocket{}, p.Sockets...)
				for k := range process.Sockets {
					process.Sockets[k].Socket.Owners = nil
				}
			}
			wire.Processes[p.PID] = &process
		}
		wire.Sockets[i] = entry
	}
	return json.Marshal(wire)
}

func (s *Snapshot) UnmarshalJSON(data []byte) error {
	var version struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &version); err != nil {
		return err
	}
	if version.SchemaVersion == 0 {
		var plain snapshotFields
		if err := json.Unmarshal(data, &plain); err != nil {
			return err
		}
		result := Snapshot(plain)
		restoreSharedProcesses(&result)
		*s = result
		return nil
	}
	if version.SchemaVersion != 2 {
		return fmt.Errorf("unsupported snapshot schema version %d", version.SchemaVersion)
	}
	var wire snapshotJSON
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	for pid, p := range wire.Processes {
		if p == nil || p.PID != pid {
			return fmt.Errorf("invalid process entry %d", pid)
		}
	}
	result := Snapshot(wire.snapshotFields)
	if wire.Sockets != nil {
		result.Sockets = make([]Socket, len(wire.Sockets))
	}
	for i, entry := range wire.Sockets {
		socket := Socket(entry.socketFields)
		if entry.Owners != nil {
			socket.Owners = make([]Owner, len(entry.Owners))
		}
		for j, owner := range entry.Owners {
			p, exists := wire.Processes[owner.PID]
			if !exists {
				return fmt.Errorf("socket references missing process %d", owner.PID)
			}
			socket.Owners[j] = Owner{Process: p, FDs: owner.FDs}
		}
		result.Sockets[i] = socket
	}
	restoreSharedProcesses(&result)
	*s = result
	return nil
}

// Restore shared pointers in legacy snapshots and shared parent identities.
func restoreSharedProcesses(snapshot *Snapshot) {
	processes := map[int]*Process{}
	parents := map[int]*ParentProcess{}
	for i := range snapshot.Sockets {
		for j := range snapshot.Sockets[i].Owners {
			owner := &snapshot.Sockets[i].Owners[j]
			if owner.Process == nil {
				continue
			}
			p := owner.Process
			if shared := processes[p.PID]; shared != nil {
				owner.Process = shared
				continue
			}
			processes[p.PID] = p
			if p.Parent != nil {
				if shared := parents[p.Parent.PID]; shared != nil {
					p.Parent = shared
				} else {
					parents[p.Parent.PID] = p.Parent
				}
			}
		}
	}
}
