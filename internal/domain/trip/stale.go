package trip

import (
	"time"

	"github.com/google/uuid"
)

// StaleTrip — поездка, по которой давно не приходило координат.
// LastSeenAt — момент последней координаты или начала поездки, если координат не было.
type StaleTrip struct {
	ID         uuid.UUID
	DriverID   uuid.UUID
	LastSeenAt time.Time
}
