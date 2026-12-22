# BlueZ for the containers that talk to the printer. The host needs no Bluetooth stack of its own.
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends bluez dbus rfkill \
 && rm -rf /var/lib/apt/lists/*
COPY bluez-entrypoint.sh /usr/local/bin/
ENTRYPOINT ["bluez-entrypoint.sh"]
