-- Only a direct read from the frame can populate the Bluetooth wake target.
ALTER TABLE devices ADD COLUMN bt_wake_mac TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN bt_wake_mode TEXT NOT NULL DEFAULT '';
