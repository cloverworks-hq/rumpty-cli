package billing

import "strings"

// labels turns the API's resource types, metrics and units into friendly
// words. A value that is not listed is shown as the API sent it.
var labels = map[string]string{
	"vm":                "VM",
	"database":          "Database",
	"deployment":        "App",
	"k8s_node":          "Kubernetes node",
	"load_balancer":     "Load balancer",
	"volume":            "Volume",
	"deployment_volume": "App storage",
	"object_storage":    "Bucket",
	"snapshot":          "Snapshot",
	"artifact_storage":  "Build cache",
	"inference":         "AI inference",
	"gb_month":          "GB-month",
	"hour":              "hours",
}

// storageTypes are billed by how much is stored, so a zero price means
// "by usage" rather than free.
var storageTypes = map[string]bool{
	"volume":            true,
	"deployment_volume": true,
	"object_storage":    true,
	"snapshot":          true,
	"artifact_storage":  true,
}

func label(raw string) string {
	if v, ok := labels[raw]; ok {
		return v
	}
	return raw
}

// planLabel is the plan name shown in BILLABLE NOW. Databases add their
// engine, which only the plan slug tells apart.
func planLabel(resourceType, slug, name string) string {
	if name == "" {
		name = slug
	}
	if resourceType != "database" {
		return name
	}
	switch {
	case strings.HasPrefix(slug, "database-mysql"):
		return name + " (MySQL)"
	case strings.HasPrefix(slug, "database-redis"):
		return name + " (Redis)"
	case strings.HasPrefix(slug, "database-"):
		return name + " (PostgreSQL)"
	}
	return name
}

// priceLabel is the text for a price of zero: storage is billed by usage,
// anything else at zero is free.
func priceLabel(resourceType string) string {
	if storageTypes[resourceType] {
		return "by usage"
	}
	return "free"
}
