// Package inventory defines the public, deliberately restricted resource view.
package inventory

type Condition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}
type Container struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}
type Resource struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"`
	Namespace  string      `json:"namespace"`
	Name       string      `json:"name"`
	Version    string      `json:"version"`
	Status     string      `json:"status"`
	Created    string      `json:"created"`
	Conditions []Condition `json:"conditions"`
	Containers []Container `json:"containers"`
	Revision   string      `json:"revision,omitempty"`
}
type Event struct {
	ID         string `json:"id"`
	Namespace  string `json:"namespace"`
	ResourceID string `json:"resourceId"`
	Type       string `json:"type"`
	Reason     string `json:"reason"`
	Message    string `json:"message"`
	Time       string `json:"time"`
	FirstSeen  string `json:"firstSeen,omitempty"`
	Count      int64  `json:"count,omitempty"`
}
type EventGroup struct {
	ID         string   `json:"id"`
	Namespace  string   `json:"namespace"`
	ResourceID string   `json:"resourceId"`
	Type       string   `json:"type"`
	Reason     string   `json:"reason"`
	Message    string   `json:"message"`
	FirstSeen  string   `json:"firstSeen"`
	LastSeen   string   `json:"lastSeen"`
	Count      int64    `json:"count"`
	EventIDs   []string `json:"eventIds"`
	Truncated  bool     `json:"truncated"`
}
