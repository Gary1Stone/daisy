package api

import (
	"github.com/gbsto/daisy/choices"
	"github.com/gbsto/daisy/m30"
)

type Payload struct {
	Cmd       string            `json:"Cmd"`
	ApiKey    string            `json:"ApiKey"`
	Data      string            `json:"Data"`
	Pin       string            `json:"Pin"`
	Email     string            `json:"Email"`
	Choices   []choices.Choices `json:"Choices"`
	Computers []Computers       `json:"Computers"`
	M30status []m30.M30status   `json:"M30status"`
	M30online []m30.M30online   `json:"M30online"`
	Profiles  []Profiles        `json:"Profiles"`
	Sightings []Sightings       `json:"Sightings"`
	Speedtest []Speedtest       `json:"Speedtest"`
}

// THIS IS A DUPLICATE - HAVE TO FIX
type Sightings struct {
	Id        int    `json:"id"`        // Primary key, autonumber
	Email     string `json:"email"`     // Who saw it
	Eid       int    `json:"eid"`       // Who saw it, if they have a uid
	Timestamp int64  `json:"timestamp"` // When the sighting occured
	Cid       int    `json:"cid"`       // Computer they saw
	Site      string `json:"site"`      // What site the device was at
	Office    string `json:"office"`    // What office the device was in
	Location  string `json:"location"`  // Where the device was (in drawer, on desk)
	Gid       int    `json:"gid"`       // If a group had ownership
	Uid       int    `json:"uid"`       // If a user had ownership
	Comment   string `json:"comment"`   // Comment such as: a student has it, or is it broken
	Sent      bool   `json:"sent"`      // Was this sent to the daisy server
	Api_key   string `json:"api_key"`   // placeholder for the API Key to send to the daisy server
}
