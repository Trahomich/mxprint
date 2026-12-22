#!/bin/bash
# Runs a system bus and BlueZ on it for the other containers. The bus socket lives in /run/dbus,
# which they share through a volume.
set -u
mkdir -p /run/dbus
rm -f /run/dbus/system_bus_socket /run/dbus/pid
dbus-daemon --system --fork
bluetoothd --nodetach &

# The adapter comes up powered off, and the printer needs it on.
if rfkill list 2>/dev/null | grep -q 'Soft blocked: yes'; then
	rfkill unblock bluetooth
fi
for _ in $(seq 1 30); do
	if bluetoothctl power on 2>&1 | grep -q succeeded; then
		echo "adapter powered on"
		break
	fi
	sleep 1
done
bluetoothctl show | grep -E 'Controller|Powered|Discovering'

# Keep the container alive as long as bluetoothd runs.
wait
