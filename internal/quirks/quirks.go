package quirks

// RawBody lists operations that expect a plain file as the body. The document
// only mentions them in the description.
var RawBody = map[string]bool{"upload_favorite_item": true, "restore_favorite_file": true}

// Inbound lists operations only a third-party service can call. They get no
// method: Stripe signs its webhooks with its own key.
var Inbound = map[string]bool{"process_stripe_webhook": true}

// Open lists Go types for which the server sends more fields than its schema
// knows. They get an Extra field.
var Open = map[string]bool{
	"NodeStatsResponseNodeClusterMetrics": true,
	"VoiceStateResponse":                  true, // region_id and server_id
}
