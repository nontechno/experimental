package ui

import (
	"sort"
	"strings"

	"sockets/internal/discovery"
)

var selectionNames = [4]string{"Protocols", "States", "Users", "Types"}

// nil means unrestricted, an empty map selects nothing. Values retain labels
// for selections whose sockets disappear between snapshots.
type selections [4]map[string]string

func (s selections) active() bool {
	for _, selected := range s {
		if selected != nil {
			return true
		}
	}
	return false
}

func (s selections) matches(sock discovery.Socket) bool {
	values := [4][]string{{sock.Protocol}, {sock.State}, nil, {sock.Type}}
	for key := range socketUsers(sock) {
		values[2] = append(values[2], key)
	}
	for category, selected := range s {
		if selected == nil {
			continue
		}
		match := false
		for _, key := range values[category] {
			if _, ok := selected[key]; ok {
				match = true
				break
			}
		}
		if !match {
			return false
		}
	}
	return true
}

func (s selections) description() string {
	var parts []string
	for i, selected := range s {
		if selected == nil {
			continue
		}
		labels := []string{}
		for _, label := range selected {
			labels = append(labels, label)
		}
		sort.Strings(labels)
		value := strings.Join(labels, ", ")
		if len(labels) == 0 {
			value = "none"
		}
		parts = append(parts, strings.ToLower(selectionNames[i])+"="+value)
	}
	return strings.Join(parts, " · ")
}

func socketUsers(sock discovery.Socket) map[string]string {
	users := map[string]string{}
	for _, o := range sock.Owners {
		p := o.Process
		if uid := strings.Fields(p.Status["Uid"]); len(uid) > 0 {
			label := "UID " + uid[0]
			if p.User != "" {
				label = p.User + " (" + label + ")"
			}
			users["uid:"+uid[0]] = label
		} else if p.User != "" {
			users["name:"+p.User] = p.User
		}
	}
	if len(users) == 0 {
		if sock.UID != "" {
			users["uid:"+sock.UID] = "UID " + sock.UID
		} else {
			users["unknown"] = "(unknown owner)"
		}
	}
	return users
}

type choice struct{ key, label string }

func (v *view) selectionChoices() [4][]choice {
	sets := [4]map[string]string{{}, {}, {}, {}}
	for _, sock := range v.snapshot.Sockets {
		sets[0][sock.Protocol] = sock.Protocol
		sets[1][sock.State] = sock.State
		sets[3][sock.Type] = sock.Type
		for key, label := range socketUsers(sock) {
			// Prefer a resolved username over an ownerless UID-only label.
			if old, ok := sets[2][key]; !ok || strings.HasPrefix(old, "UID ") {
				sets[2][key] = label
			}
		}
	}
	var result [4][]choice
	for i := range sets {
		for key, label := range sets[i] {
			if label == "" {
				label = "(unknown)"
			}
			result[i] = append(result[i], choice{key, label})
		}
		sort.Slice(result[i], func(a, b int) bool { return result[i][a].label < result[i][b].label })
	}
	return result
}
