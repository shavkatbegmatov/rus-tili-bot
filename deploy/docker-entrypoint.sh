#!/bin/sh
# Container entrypoint: runs the bot as the unprivileged "app" user.
#
# Images up to v1.4.0 ran as root, so an existing /data volume can hold root-owned files.
# They are handed over to "app" before dropping privileges, so upgrades keep working
# (rolling back to an older root image still works too).
set -eu

data_dir="${DATA_DIR:-/data}"

if [ "$(id -u)" = "0" ]; then
	mkdir -p "$data_dir"
	find "$data_dir" ! -user app -exec chown app:app {} +
	exec setpriv --reuid=app --regid=app --clear-groups --no-new-privs -- "$@"
fi

# Already started as a non-root user (e.g. `docker run --user`): nothing to drop.
exec "$@"
