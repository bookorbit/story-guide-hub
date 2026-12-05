# Deploying the story guide hub

The hub runs as one container beside a reverse proxy, such as Nginx Proxy Manager, which terminates
HTTPS and is the only thing that can reach it. They share a Docker network of their own,
`guidehub-edge`, and the hub trusts only the proxy's fixed address on it to say who a visitor is. The
container publishes no port, runs as a non-root user on a read-only file system without
capabilities, and is held to 256 MB of memory and one CPU.

```
browser ──HTTPS──> proxy (172.31.250.2) ──guidehub-edge──> guidehub :8080 ──> /data
```

The examples use `guides.example.org`. Replace it with the hub's own host name.

## 1. Accounts and DNS

1. **DNS**: an A record `guides.example.org` pointing at the server.
2. **GitHub OAuth app** (organisation or personal settings > Developer settings > OAuth Apps > New):
   - Homepage URL `https://guides.example.org`
   - Authorization callback URL `https://guides.example.org/auth/github/callback`
   - Leave device flow off. Generate a client secret.
3. **Cloudflare Turnstile** (Cloudflare dashboard > Turnstile > Add widget):
   - Hostname `guides.example.org`, widget mode **Managed**, pre-clearance off.
   - Keep the site key and the secret key.

## 2. The server

```sh
mkdir -p /opt/guidehub && cd /opt/guidehub
# copy deploy/compose.yml and deploy/guidehub.env.example here
cp guidehub.env.example guidehub.env && chmod 600 guidehub.env
# fill in the GitHub and Turnstile keys and HUB_CONTACT_EMAIL
docker compose up -d                 # creates the guidehub-edge network
docker network connect --ip 172.31.250.2 guidehub-edge nginx-proxy-manager
docker compose logs -f guidehub     # "[hub.serve] [start] - serving"
docker inspect guidehub --format '{{.State.Health.Status}}'   # healthy
```

`docker network connect` lasts until the proxy's container is recreated. To keep it, add the network
to the proxy's own compose file:

```yaml
services:
  nginx-proxy-manager:
    networks:
      default:
      guidehub-edge:
        ipv4_address: 172.31.250.2
networks:
  guidehub-edge:
    external: true
```

The hub refuses to start without HTTPS in `HUB_PUBLIC_URL`, the GitHub keys, the Turnstile keys and
`HUB_TRUSTED_PROXIES`, and says which are missing. If `172.31.250.0/29` is taken on the host, pick
another `/29` and change the two addresses and `HUB_TRUSTED_PROXIES` to match.

## 3. Nginx Proxy Manager

The files are in `deploy/nginx-proxy-manager/`.

1. Copy `http_top.conf` to `/data/nginx/custom/http_top.conf` in the Nginx Proxy Manager data
   volume. It defines the per-address rate-limit zones.
2. Disable request logging for the hub in Nginx Proxy Manager's proxy-host template. Its standard
   access and error logs can record visitor addresses. Adding another error log in the Advanced field
   leaves the standard one enabled.

   Generate the override from the stock template in the installed image. From the project directory,
   run:

   ```sh
   npm_image=$(docker inspect --format '{{.Image}}' nginx-proxy-manager)
   template_container=$(docker create "$npm_image")
   docker cp "$template_container:/app/templates/proxy_host.conf" ./npm-proxy_host.stock.conf
   docker rm "$template_container"
   sh deploy/nginx-proxy-manager/private-logs.sh ./npm-proxy_host.stock.conf > ./npm-proxy_host.private.conf
   ```

   Bind-mount the result in the Nginx Proxy Manager service's Compose file, then recreate that service.

   ```yaml
   volumes:
     - ./npm-proxy_host.private.conf:/app/templates/proxy_host.conf:ro
   ```

   The template changes logging only for proxy hosts whose forward host is `guidehub`. For an existing
   proxy host, save it again so Nginx Proxy Manager regenerates its configuration. Repeat the template
   step when upgrading Nginx Proxy Manager, using the stock template from the new image.
3. Add a proxy host:
   - Domain `guides.example.org`, scheme `http`, forward host `guidehub`, port `8080`.
   - Turn on *Block Common Exploits*. Leave *Websockets Support* and caching off.
   - SSL: request a Let's Encrypt certificate, turn on *Force SSL*, *HTTP/2* and *HSTS*.
   - Advanced: paste `proxy-host.conf`.
4. Inspect the hub's effective server block with `docker exec nginx-proxy-manager nginx -T`.
   Its logging directives should be `access_log off` and `error_log /dev/null`. Check the public
   response with `curl -sI https://guides.example.org/ | grep -i content-security-policy`.

If Cloudflare's proxy (the orange cloud) is ever put in front, nginx must be told to take the
visitor's address from `CF-Connecting-IP` (`real_ip_header` with Cloudflare's ranges), or every
visitor shares Cloudflare's addresses and their limits.

Another reverse proxy works the same way: it must terminate HTTPS, send the visitor's address in
`X-Real-IP`, be the only address in `HUB_TRUSTED_PROXIES`, keep the response-specific content
security policy the hub sends, and not log visitor addresses.

## 4. Updates

CI publishes `ghcr.io/bookorbit/story-guide-hub:latest` from `main`. To update by hand:

```sh
docker compose pull && docker compose up -d
```

The container carries the label `com.centurylinklabs.watchtower.enable=true`, so a Watchtower
configured to watch labelled containers updates it. If it watches named containers instead, add
`guidehub` to them.

BookOrbit loads `/bookorbit/frame` inside its Story Guide card for the human check and uses the
existing GitHub OAuth app and Managed Turnstile widget. Keep the frame's response-specific content
security policy intact in the proxy. Other hub pages keep their frame restrictions.

Settings in `guidehub.env` override the defaults built into the image, so a changed default does not
reach an existing installation until the value is removed or updated there.

## 5. Backups

The hub keeps its state in the `/data` volume: the SQLite database, the session key `secret.key` and
the guide files in `guides/`. Keep the three together; they are only consistent as a set. The archive
holds the session key, so store it as privately as the environment file.

`guidehub admin backup <path>` writes a checked, consistent copy of the database. Stop the hub while
staging a backup so the guide files and the database come from the same point in time, and keep
moderation commands paused until the service restarts. Staging needs space for the guide files and
uses `sqlite3`, `rsync` and `sha256sum` on the host.

```sh
(
  set -eu
  umask 077
  stamp=$(date -u +%Y%m%dT%H%M%SZ)
  stage=$(mktemp -d)
  container=$(docker compose ps -q guidehub)
  image=$(docker inspect --format '{{.Image}}' "$container")
  volume=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/data"}}{{.Source}}{{end}}{{end}}' "$container")
  db="backup-$stamp.db"
  echo "Staging backup in $stage"
  trap 'docker compose start guidehub' EXIT
  docker compose stop guidehub
  docker run --rm --network none --read-only --volumes-from "$container" "$image" admin backup "/data/$db"
  sudo cat "$volume/$db" > "$stage/hub.db"
  sudo cat "$volume/secret.key" > "$stage/secret.key"
  sudo rsync -a --chown="$(id -un):$(id -gn)" "$volume/guides/" "$stage/guides/"
  sudo rm "$volume/$db"
  docker compose start guidehub
  trap - EXIT

  test "$(sqlite3 -readonly "$stage/hub.db" 'PRAGMA quick_check')" = ok
  sqlite3 -readonly "$stage/hub.db" "
    SELECT DISTINCT file_hash || '  guides/' || substr(file_hash, 1, 2) || '/' || file_hash || '.storyguide'
    FROM guides WHERE status IN ('active', 'held', 'hidden');
  " > "$stage/guides.sha256"
  if [ -s "$stage/guides.sha256" ]; then
    (cd "$stage" && sha256sum --check --quiet guides.sha256)
  fi
  rsync -a "$stage/" "backup-host:/backups/guidehub/$stamp/"
)
```

Keep each backup together. On restore into a fresh data volume, copy `hub.db`, `secret.key`, and
`guides/` from the same backup. Set the owner to UID and GID 65532, verify the copied files with
`guides.sha256`, then start the hub. Remove the local staging copy once the offsite copy is checked.

Before restoring the public hub from an older backup, review the removals and takedowns that
happened after the snapshot, so a deleted guide does not come back. To test a restore, start a
separate container from the hub image with `--network none`, `HUB_DEV=1`,
`HUB_ADDR=127.0.0.1:8080` and `HUB_PUBLIC_URL=http://localhost:8080`, with placeholder values for the
GitHub and Turnstile settings, then run `guidehub admin stats` inside it.

## 6. Moderation

Name the admins in `guidehub.env` and restart with `docker compose up -d`:

```sh
HUB_ADMIN_GITHUB_IDS=1234,5678           # ids, comma separated; from https://api.github.com/users/<login>
```

Signed in, an admin gets an **Admin** link: the guides that are held, hidden or reported, and the
banned accounts. A guide's page then also has the buttons to make it public, dismiss its reports,
hide it, delete it or ban its publisher, and lets the admin download it to check it in BookOrbit. To
everybody else `/admin` does not exist.

The command line does the same and more, such as address bans and exemptions:

```sh
docker exec guidehub guidehub admin              # every command
docker exec guidehub guidehub admin pending      # held for review and hidden by reports
docker exec guidehub guidehub admin reports
docker exec guidehub guidehub admin show <guide>
docker exec guidehub guidehub admin approve <guide>
docker exec guidehub guidehub admin delete <guide> copyright takedown
docker exec guidehub guidehub admin ban-publisher <guide> -purge spam
docker exec guidehub guidehub admin ban <login or id:GitHub id> -purge spam
docker exec guidehub guidehub admin ban-ip 203.0.113.0/24 -days 7 scraping
docker exec guidehub guidehub admin exempt <GitHub id>   # an account younger than 30 days; id from https://api.github.com/users/<login>
```

A guide id is the last part of its page address. Deleting a guide keeps its fingerprints, so
neither it nor a copy of it can be published again.

## 7. Budgets

| Resource | Limit | Where |
| --- | --- | --- |
| Memory | 256 MB hard, 200 MiB soft for Go | `compose.yml` |
| CPU | 1 core, 1 upload read and checked at a time, more told to retry | `compose.yml`, `HUB_CHECK_CONCURRENCY` |
| Requests | 256 at once, then 503 | built in |
| Disk | 2 GB of guides; publishing stops when under 3 GB is free | `HUB_MAX_STORAGE_BYTES`, `HUB_MIN_FREE_DISK_BYTES` |
| Logs | 3 x 10 MB | `compose.yml` |

The disk floor protects whatever else runs on the same host. Lower it only with the other services in
mind.

## 8. Hardening the host

- Publish the proxy's admin page on `127.0.0.1` only and reach it through an SSH tunnel. Nginx Proxy
  Manager publishes it on every interface by default.
- Publish no other container's port on `0.0.0.0` unless it must be public. If the proxy reaches a
  service over a Docker network, publish that service on `127.0.0.1` too.
- A firewall allowing only 22, 80 and 443 (`ufw default deny incoming`, then allow those) closes
  anything published by mistake later.
