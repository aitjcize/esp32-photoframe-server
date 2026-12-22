package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aitjcize/esp32-photoframe-server/backend/internal/model"
	"github.com/aitjcize/esp32-photoframe-server/backend/pkg/photoframe"
)

func TestUpdateWakeTarget(t *testing.T) {
	const other = "11:22:33:44:55:66"
	for name, tc := range map[string]struct {
		sysInfo   string // "" for no answer
		stored    string
		mac, mode string
	}{
		"learned":              {`{"bt_wake":{"mode":"pulse","mac":"` + wakeMAC + `"}}`, "", wakeMAC, "pulse"},
		"link":                 {`{"bt_wake":{"mode":"link","mac":"` + wakeMAC + `"}}`, wakeMAC, wakeMAC, "link"},
		"no mode":              {`{"bt_wake":{"mac":"` + wakeMAC + `"}}`, other, wakeMAC, "pulse"},
		"lowercase address":    {`{"bt_wake":{"mac":"aa:bb:cc:dd:ee:ff"}}`, "", wakeMAC, "pulse"},
		"address unread":       {`{"bt_wake":{}}`, wakeMAC, wakeMAC, "pulse"},
		"address never read":   {`{"bt_wake":{}}`, "", "", ""},
		"address not entered":  {`{"bt_wake":{"mac":""}}`, wakeMAC, "", ""},
		"malformed address":    {`{"bt_wake":{"mac":"bad"}}`, wakeMAC, "", ""},
		"broadcast address":    {`{"bt_wake":{"mac":"FF:FF:FF:FF:FF:FF"}}`, wakeMAC, "", ""},
		"unknown mode":         {`{"bt_wake":{"mode":"future","mac":"` + wakeMAC + `"}}`, wakeMAC, "", ""},
		"unknown mode, no mac": {`{"bt_wake":{"mode":"future"}}`, wakeMAC, "", ""},
		"mode not a string":    {`{"bt_wake":{"mode":7,"mac":"` + wakeMAC + `"}}`, wakeMAC, "", ""},
		"null mode":            {`{"bt_wake":{"mode":null,"mac":"` + wakeMAC + `"}}`, wakeMAC, "", ""},
		"name ignored":         {`{"bt_wake":{"mac":"` + wakeMAC + `","name":"PhotoFrame DAFC8"}}`, "", wakeMAC, "pulse"},
		"mac not a string":     {`{"bt_wake":{"mac":7}}`, wakeMAC, "", ""},
		"not wakeable":         {`{}`, wakeMAC, "", ""},
		"null, not an object":  {`{"bt_wake":null}`, wakeMAC, "", ""},
		"true, not an object":  {`{"bt_wake":true}`, wakeMAC, "", ""},
		"text, not an object":  {`{"bt_wake":"pulse"}`, wakeMAC, "", ""},
		"list, not an object":  {`{"bt_wake":[]}`, wakeMAC, "", ""},
		"no answer":            {"", wakeMAC, wakeMAC, "pulse"},
	} {
		t.Run(name, func(t *testing.T) {
			var info *photoframe.SystemInfo
			if tc.sysInfo != "" {
				require.NoError(t, json.Unmarshal([]byte(tc.sysInfo), &info))
			}
			d := model.Device{BTWakeMAC: tc.stored}
			if tc.stored != "" {
				d.BTWakeMode = "pulse"
			}
			before := d
			changed := UpdateWakeTarget(&d, info)
			require.Equal(t, tc.mac, d.BTWakeMAC)
			require.Equal(t, tc.mode, d.BTWakeMode)
			require.Equal(t, before.BTWakeMAC != d.BTWakeMAC || before.BTWakeMode != d.BTWakeMode, changed)
		})
	}
}
