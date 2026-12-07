// Package vinmock is a stand-in for an external VIN decoding service, and the adapter that
// makes it a vehicle.VINDecoder.
//
// Client plays the external provider (the Adaptee). It answers the way such APIs commonly do:
// raw JSON, every attribute a {"Variable", "Value"} pair, every value a string in the
// provider's own vocabulary ("Gasoline", "Sedan/Saloon", "1968.0"). Adapter (adapter.go)
// translates that into vehicle.DecodedVIN. Replacing the mock with a real provider means
// writing another adapter; the vehicle module doesn't change.
package vinmock

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// response is the provider's answer.
type response struct {
	Count          int      `json:"Count"`
	Message        string   `json:"Message"`
	SearchCriteria string   `json:"SearchCriteria"`
	Results        []result `json:"Results"`
}

// result is one attribute. Value is null when the provider doesn't know it.
type result struct {
	Variable   string  `json:"Variable"`
	VariableID int     `json:"VariableId"`
	Value      *string `json:"Value"`
}

// Names of the provider's variables that the adapter reads.
const (
	varMake           = "Make"
	varModel          = "Model"
	varTrim           = "Trim"
	varModelYear      = "Model Year"
	varFuelPrimary    = "Fuel Type - Primary"
	varFuelSecondary  = "Fuel Type - Secondary"
	varElectrified    = "Electrification Level"
	varTransmission   = "Transmission Style"
	varDriveType      = "Drive Type"
	varBodyClass      = "Body Class"
	varDisplacementCC = "Displacement (CC)"
	varPowerHP        = "Engine Brake (hp) From"
	varErrorCode      = "Error Code"
	varErrorText      = "Error Text"
)

// errorCodeOK is the provider's "decoded" code; anything else means it couldn't decode.
const errorCodeOK = "0"

// Client is the fake provider client: a fixed set of known VINs, answered from memory.
type Client struct {
	vehicles map[string]map[string]string // VIN → variable → value
}

// NewClient returns a client that knows the sample cars below.
func NewClient() *Client {
	return &Client{vehicles: sampleVehicles()}
}

// DecodeVINValues is the provider's call: JSON for the VIN. An unknown VIN is not a Go error,
// just like over HTTP: the answer says so in its "Error Code".
func (c *Client) DecodeVINValues(ctx context.Context, vin string) ([]byte, error) {
	if err := ctx.Err(); err != nil { // a real call would be cut off by the deadline too
		return nil, fmt.Errorf("vinmock: %w", err)
	}
	vars, ok := c.vehicles[vin] // read only: Client is shared by concurrent requests
	code, text := errorCodeOK, ""
	if !ok {
		code, text = "11", "11 - No match for this VIN"
	}
	resp := response{Message: "Results returned successfully", SearchCriteria: "VIN:" + vin}
	add := func(name string, value *string) {
		resp.Results = append(resp.Results, result{Variable: name, Value: value})
	}
	for _, name := range slices.Sorted(maps.Keys(vars)) { // stable order, like a real API
		v := vars[name]
		add(name, &v)
	}
	add(varErrorCode, &code)
	if text != "" {
		add(varErrorText, &text)
	}
	add("Plant Country", nil) // the provider sends variables it doesn't know as null
	resp.Count = len(resp.Results)
	return json.Marshal(resp)
}

// sampleVehicles are the cars the mock knows, in the provider's vocabulary. The VINs are made
// up but well-formed. Missing variables are ones the provider wouldn't know.
func sampleVehicles() map[string]map[string]string {
	return map[string]map[string]string{
		"WVWZZZ3CZJE123456": { // diesel wagon, DSG
			varMake: "VOLKSWAGEN", varModel: "Passat", varTrim: "B8 Variant", varModelYear: "2018",
			varFuelPrimary: "Diesel", varTransmission: "Dual-Clutch Transmission (DCT)",
			varDriveType: "FWD/Front-Wheel Drive", varBodyClass: "Wagon",
			varDisplacementCC: "1968.0", varPowerHP: "150",
		},
		"5YJ3E7EB2MF123456": { // electric sedan: no displacement
			varMake: "TESLA", varModel: "Model 3", varTrim: "Long Range", varModelYear: "2021",
			varFuelPrimary: "Electric", varElectrified: "BEV (Battery Electric Vehicle)",
			varTransmission: "Automatic", varDriveType: "AWD/All-Wheel Drive",
			varBodyClass: "Sedan/Saloon", varPowerHP: "440",
		},
		"UU1HSDACN45123456": { // petrol + LPG, manual; provider has no power figure
			varMake: "DACIA", varModel: "Logan", varModelYear: "2019",
			varFuelPrimary: "Gasoline", varFuelSecondary: "Liquefied Petroleum Gas (propane or LPG)",
			varTransmission: "Manual/Standard", varDriveType: "FWD/Front-Wheel Drive",
			varBodyClass: "Sedan/Saloon", varDisplacementCC: "898.0",
		},
		"JTMW43FV40D123456": { // hybrid SUV, CVT
			varMake: "TOYOTA", varModel: "RAV4", varModelYear: "2020",
			varFuelPrimary: "Gasoline", varFuelSecondary: "Electric",
			varElectrified:  "Strong HEV (Hybrid Electric Vehicle)",
			varTransmission: "Continuously Variable Transmission (CVT)",
			varDriveType:    "4WD/4-Wheel Drive/4x4", varBodyClass: "Sport Utility Vehicle (SUV)/Multi-Purpose Vehicle (MPV)",
			varDisplacementCC: "2487.0", varPowerHP: "218",
		},
		"WBA8E5G50GNU12345": { // plug-in hybrid, RWD; a body class the platform has no category for
			varMake: "BMW", varModel: "3 Series", varTrim: "330e", varModelYear: "2016",
			varFuelPrimary: "Gasoline", varElectrified: "PHEV (Plug-in Hybrid Electric Vehicle)",
			varTransmission: "Automatic", varDriveType: "RWD/Rear-Wheel Drive",
			varBodyClass: "Limousine", varDisplacementCC: "1998.0", varPowerHP: "252",
		},
	}
}
