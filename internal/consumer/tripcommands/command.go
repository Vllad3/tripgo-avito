package tripcommands

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

type Command struct {
	CommandID  uuid.UUID
	UserID     uuid.UUID
	DriverID   uuid.UUID
	StartPoint trip.Point
	EndPoint   trip.Point
	Price      int64
	IssuedAt   time.Time
}

type rawCommand struct {
	CommandID  string          `json:"command_id"`
	UserID     string          `json:"user_id"`
	DriverID   string          `json:"driver_id"`
	StartPoint *rawCoordinates `json:"start_point"`
	EndPoint   *rawCoordinates `json:"end_point"`
	Price      int64           `json:"price"`
	IssuedAt   time.Time       `json:"issued_at"`
}

type rawCoordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

func ParseCommand(payload []byte) (Command, error) {
	var raw rawCommand
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Command{}, &trip.ValidationError{Field: "body", Message: "must be a valid JSON object"}
	}

	commandID, err := parseUUID("command_id", raw.CommandID)
	if err != nil {
		return Command{}, err
	}
	userID, err := parseUUID("user_id", raw.UserID)
	if err != nil {
		return Command{}, err
	}
	driverID, err := parseUUID("driver_id", raw.DriverID)
	if err != nil {
		return Command{}, err
	}

	start, err := parseCoordinates("start_point", raw.StartPoint)
	if err != nil {
		return Command{}, err
	}
	end, err := parseCoordinates("end_point", raw.EndPoint)
	if err != nil {
		return Command{}, err
	}

	if raw.IssuedAt.IsZero() {
		return Command{}, &trip.ValidationError{Field: "issued_at", Message: "must not be empty"}
	}

	return Command{
		CommandID:  commandID,
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: start,
		EndPoint:   end,
		Price:      raw.Price,
		IssuedAt:   raw.IssuedAt.UTC(),
	}, nil
}

func parseCoordinates(field string, value *rawCoordinates) (trip.Point, error) {
	if value == nil {
		return trip.Point{}, &trip.ValidationError{Field: field, Message: "must not be empty"}
	}
	if value.Latitude == nil || value.Longitude == nil {
		return trip.Point{}, &trip.ValidationError{Field: field, Message: "must contain latitude and longitude"}
	}
	return trip.Point{Latitude: *value.Latitude, Longitude: *value.Longitude}, nil
}

func parseUUID(field, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, &trip.ValidationError{Field: field, Message: "must be a valid UUID"}
	}
	return id, nil
}

func (c Command) String() string {
	return fmt.Sprintf("command %s for driver %s", c.CommandID, c.DriverID)
}
