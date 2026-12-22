#!/bin/bash
# Runs a system bus and BlueZ on it for the other containers. The bus socket lives in /run/dbus,
# which they share through a volume.
set -u
mkdir -p /run/dbus
rm -f /run/dbus/system_bus_socket /run/dbus/pid
dbus-daemon --system --fork
bluetoothd --nodetach &
bluetoothd_pid=$!

log() { echo "$(date -u +%FT%TZ) $*"; }

power_on() {
	if rfkill list 2>/dev/null | grep -q 'Soft blocked: yes'; then
		rfkill unblock bluetooth
	fi
	for _ in $(seq 1 30); do
		if bluetoothctl power on 2>&1 | grep -q succeeded; then
			log "adapter powered on"
			return 0
		fi
		sleep 1
	done
	log "adapter did not power on"
	return 1
}

power_off() {
	for _ in $(seq 1 30); do
		if bluetoothctl power off 2>&1 | grep -q succeeded; then
			return 0
		fi
		sleep 1
	done
	return 1
}

# After a crash of bluetoothd the kernel can leave a cheap dongle in a state where every scan is
# refused ("hci0: Opcode 0x200b failed: -16"), and only a power cycle clears that. So the adapter is
# switched off and on again whenever this container starts, and the watchdog below does the same
# while it runs as soon as the kernel log shows refused scans again.
power_off && sleep 2
power_on
bluetoothctl show | grep -E 'Controller|Powered'

# Two refusals in two minutes mean stuck; one may be a coincidence. The kernel log is a ring that
# drops its oldest lines, so lines are told apart by their time, not by their number.
(
	# Time of the newest kernel line, in microseconds since boot, or 0 without kernel lines.
	stamp() {
		local l
		l=$(dmesg | tail -n 1)
		l=${l#\[}
		l=${l%%]*}
		echo "${l//[ .]/}"
	}
	# Refused scans among the kernel lines that are newer than $1.
	refusals() {
		local n=0 line ts
		while IFS= read -r line; do
			ts=${line#\[}
			ts=${ts%%]*}
			ts=${ts//[ .]/}
			[[ $ts =~ ^[0-9]+$ ]] && ((ts > ${1:-0})) || continue
			case $line in *'hci0: Opcode 0x200b failed'*) n=$((n + 1)) ;; esac
		done < <(dmesg)
		echo "$n"
	}
	mark=$(stamp)
	previous=0
	off=0
	while sleep 60; do
		now=$(stamp)
		refused=$(refusals "$mark")
		mark=$now
		if bluetoothctl show | grep -q 'Powered: yes'; then
			off=0
			if [ $((refused + previous)) -ge 2 ]; then
				log "adapter stuck: $((refused + previous)) refused scans, power cycling"
				power_off && sleep 2
				power_on
				refused=0
				mark=$(stamp)
			fi
		else
			# A dongle that was unplugged, or an adapter that went down: try again every minute.
			[ $off = 1 ] || log "adapter is off, powering on"
			off=1
			if power_on >/dev/null; then
				log "adapter powered on"
				off=0
			fi
		fi
		previous=$refused
	done
) &

# Keep the container alive as long as bluetoothd runs, and no longer: its exit is what makes the
# supervisor start everything afresh.
wait "$bluetoothd_pid"
