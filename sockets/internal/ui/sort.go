package ui

import (
	"cmp"
	"strings"

	"sockets/internal/discovery"
)

// Column order is shared by mouse sorting, keyboard sorting and the header.
var headers = []string{"PROTO", "NAMESPACE", "STATE", "PID(S)", "APPLICATION(S)", "LOCAL / PATH", "USER(S)", "TYPE", "REMOTE", "RX", "TX", "INODE"}
var sortNames = []string{"protocol", "namespace", "state", "PID", "application", "address", "user", "type", "remote", "RX", "TX", "inode"}

// Sort/filter identifiers stay stable when a display column is hidden.
func (v *view) updateColumns() {
	namespaces := map[string]bool{}
	if v.snapshot.Namespace != "" {
		namespaces[v.snapshot.Namespace] = true
	}
	for _, ns := range v.snapshot.Namespaces {
		if ns.ID != "" {
			namespaces[ns.ID] = true
		}
	}
	for _, socket := range v.snapshot.Sockets {
		if socket.Namespace != "" {
			namespaces[socket.Namespace] = true
		}
	}
	v.columns = nil
	for column := range headers {
		if column != 1 || len(namespaces) > 1 {
			v.columns = append(v.columns, column)
		}
	}
	if len(namespaces) <= 1 && v.sortBy == 1 {
		v.sortBy = 0
		v.reverse = false
	}
}

func (v *view) displayColumn(column int) int {
	for display, id := range v.columns {
		if id == column {
			return display
		}
	}
	return -1
}

func (v *view) nextSortColumn() {
	position := v.displayColumn(v.sortBy)
	if len(v.columns) > 0 {
		v.sortBy = v.columns[(position+1)%len(v.columns)]
	}
}

func compareSockets(a, b discovery.Socket, column int) int {
	switch column {
	case 0:
		return strings.Compare(a.Protocol, b.Protocol)
	case 1:
		return strings.Compare(a.Namespace, b.Namespace)
	case 2:
		return strings.Compare(a.State, b.State)
	case 3:
		return cmp.Compare(firstPID(a), firstPID(b))
	case 4:
		return strings.Compare(ownerNames(a), ownerNames(b))
	case 5:
		return strings.Compare(a.Local, b.Local)
	case 6:
		_, _, au := ownerColumns(a)
		_, _, bu := ownerColumns(b)
		return strings.Compare(au, bu)
	case 7:
		return strings.Compare(a.Type, b.Type)
	case 8:
		return strings.Compare(a.Remote, b.Remote)
	case 9, 10:
		if a.QueuesAvailable != b.QueuesAvailable {
			if a.QueuesAvailable {
				return 1
			}
			return -1
		}
		if column == 9 {
			return cmp.Compare(a.RXQueue, b.RXQueue)
		}
		return cmp.Compare(a.TXQueue, b.TXQueue)
	case 11:
		return cmp.Compare(a.Inode, b.Inode)
	}
	return 0
}

func (v *view) sortColumn(column int) {
	key := v.selectedKey()
	if v.sortBy == column {
		v.reverse = !v.reverse
	} else {
		v.sortBy = column
		v.reverse = false
	}
	v.render(key)
}

func (v *view) sortDirection() string {
	if v.reverse {
		return "▼"
	}
	return "▲"
}
