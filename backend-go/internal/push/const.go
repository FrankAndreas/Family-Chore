package push

import "time"

// clientTimeout is how long a push service may take to answer: it is called outside any transaction, but a stuck
// service would hold a goroutine (and the stop) for ever.
const clientTimeout = 15 * time.Second

// ttl is how long (seconds) a push service keeps a message for a device that is off: a day. A reminder is useless
// after that.
const ttl = 24 * 60 * 60
