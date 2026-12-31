# quick-share

A clipboard between your devices that works in any browser. Open a **topic** by name on your phone and your PC, paste text, code, images or files on one, and copy them on the other. New messages show up straight away.

- **Topics** with an optional password. Each device remembers the topics it has opened.
- **Markdown messages**, written in a rich editor (formatting from web pages and Word is kept) or as plain text. Code blocks get syntax highlighting and a copy button. **Copy** puts both formatted and plain text on the clipboard; **Copy Markdown** copies the source.
- **Files and images** up to 100 MB, stored in their own Docker volume. Images are scaled down to 1024 px, and their metadata (such as GPS) is removed.
- **Optional end-to-end encryption** for each message: the browser encrypts the text and attachments with a passphrase (PBKDF2-SHA256, 600,000 rounds → AES-GCM) that the server never receives.
- **Expiry** from 5 minutes to 10 years.
- **Abuse protection:** rate limits, automatic IP blocks that get longer each time, an allowlist, and an optional country filter through [ip2country](https://github.com/somik123/ip2country), which runs in the same compose stack.
- **Admin area:** topics (empty ones are flagged), files, messages with their IPs, blocks, activity, logs, and a Settings page where every setting is changed while the app runs. The admin account is created in the browser on first start; optional authenticator-app code.

The server is one Go program (SQLite, no outside services), with the Vue frontend built into it. The image is about 20 MB, has no shell, and runs as a non-root user.

## Run it

In [docker-compose.yml](docker-compose.yml), set `SETUP_KEY` to a long random string (at least 16 characters, e.g. `openssl rand -hex 24`) and `PUBLIC_URL` to the site's https address, then:

```sh
docker compose up -d
```

Open `<PUBLIC_URL>/admin`, enter the setup key, and create the admin account (see [Admin account](#admin-account)). You then land on **Admin > Settings**.

Data lives in named volumes: `quickshare_db` (the database, which also holds the settings and the admin account, and the generated secret key), `quickshare_files` (uploads), `quickshare_logs`, and `quickshare_ip2country_db` (ip2country's data, for the [country filter](#country-filter)).

The app is published on port 8080 of the host (change the left number under `ports` to use another). Put it behind your HTTPS reverse proxy, which connects to `http://<host IP>:8080`. The port serves plain HTTP, so the host should sit in a private network, with only the proxy reachable from the internet.

To try it on your own machine over plain HTTP, turn on `DEV_ENV` with the dev file:

```sh
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d     # http://localhost:8080
```

To build from source instead of pulling the image, add `-f docker-compose.build.yml` and `--build`.

### Admin account

On first start there is no admin. `/admin` shows a setup page instead of a login form:

1. Enter `SETUP_KEY` from `docker-compose.yml`. Without it set, setup stays locked. Wrong keys count against the admin-login rate limit and lead to an IP block like wrong passwords.
2. Choose a username and a password (at least 12 characters). The password is stored as an argon2id hash in the database.
3. Optionally add an authenticator app (time-based codes): the page shows a key to type or paste into the app, and a link that opens the app on a phone. One code from the app confirms it.

After that, `SETUP_KEY` isn't used any more and can be removed. **Admin > Account** changes the password (other admin sessions are logged out) and turns the authenticator code on, replaces it, or turns it off.

**Locked out?** Set `ADMIN_RESET: "true"` in `docker-compose.yml` and run `docker compose up -d`. Only the admin account is removed: topics, files and settings stay. Set it up again at `/admin` with `SETUP_KEY`, then **remove `ADMIN_RESET`**, or the account is removed again at every start.

### Country filter

The compose stack also runs [ip2country](https://github.com/somik123/ip2country) (container `quick-share-ip2country`, no published port). To let in only some countries, set `ALLOWED_COUNTRIES` in `docker-compose.yml` to their codes, e.g. `"SG,MY"`, and run `docker compose up -d`. Empty means off. The filter covers the whole site, `/admin` included, which is why it is set in compose and not on the Settings page: if you lock yourself out, empty `ALLOWED_COUNTRIES` and run `docker compose up -d` again.

Private (LAN) addresses and the IPs on the admin's allowlist always get in. When ip2country is down, or still building its database after its first start (a few minutes), everyone gets in. It updates its data weekly by itself. To use an ip2country you already run elsewhere, point `GEO_API_URL` at it and remove the `ip2country` service.

### nginx

```nginx
location / {
    proxy_pass http://<host IP>:8080;       # the published port
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 110m;              # at least MAX_FILE_MB (Admin > Settings)
}
location ~ ^/api/topics/[^/]+/events$ {     # live updates (Server-Sent Events)
    proxy_pass http://<host IP>:8080;       # the published port
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_buffering off;
    proxy_read_timeout 1h;
}
```

The app trusts `X-Forwarded-For` only from `TRUSTED_PROXIES`, which defaults to the private ranges (where a proxy on the same private network sits). If live updates can't get through a proxy, the page falls back to checking every 30 seconds.

## Settings

Settings come from two places:

- **`docker-compose.yml`** holds the few that matter at start-up or could lock you out if set wrong: `SETUP_KEY`, `PUBLIC_URL`, `DEV_ENV`, `TZ`, `TRUSTED_PROXIES`, `SECRET_KEY`, `ADMIN_RESET`, and the country filter (`ALLOWED_COUNTRIES`, `GEO_API_URL`). Change them there and run `docker compose up -d`.
- **Admin > Settings** holds everything else: topics, messages, files and images, live updates and cleanup, rate limits and automatic blocks, log level and retention, admin session length. Each shows its default and what it does. Saved values are kept in the database and apply straight away, without a restart. An empty box goes back to the default.

Setting one of the page settings as an environment variable has no effect (the log says so at start-up). The IP allowlist is under **Admin > Blocked IPs**.

Notes:

- Encryption and the formatted **Copy** need HTTPS or `localhost`, because browsers only allow them there. Over plain HTTP the app still works, but the Encrypt button is off.
- Anyone who guesses the name of a topic with no password can read it. Turn on `REQUIRE_TOPIC_PASSWORD` in Admin > Settings to make passwords required for new topics.
- The admin can see and delete everything except what is inside encrypted messages and files.

## Development

Everything builds and runs in Docker. Nothing needs to be installed except Docker itself.

```sh
# backend tests
docker run --rm -v "$PWD/backend:/src:ro" golang:1.27-alpine sh -c \
  "apk add --no-cache gcc musl-dev >/dev/null && cp -r /src /app && cd /app && go vet ./... && go test ./..."
# frontend tests
docker run --rm -v "$PWD/frontend:/src:ro" node:22-alpine sh -c \
  "mkdir /app && cd /src && cp -r index.html vite.config.js package.json package-lock.json public src /app/ && cd /app && npm ci && npm test"
# image + end-to-end smoke test
docker build -t quick-share:test . && bash scripts/smoke-test.sh quick-share:test
```

On every push, CI runs these tests. From `main` it also builds `linux/amd64` and `linux/arm64` images and pushes them as `somik123/quick-share:latest` and `:<short sha>`.

The previous Spring Boot version is on the `v0.7-legacy` branch.

## License

See [LICENSE](LICENSE).
