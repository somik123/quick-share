# quick-share

A clipboard between your devices that works in any browser. Open a **topic** by name on your phone and your PC, paste text, code, images or files on one, and copy them on the other. New messages show up straight away.

- **Topics** with an optional password. Each device remembers the topics it has opened.
- **Markdown messages**, written in a rich editor (formatting from web pages and Word is kept) or as plain text. Code blocks get syntax highlighting and a copy button. **Copy** puts both formatted and plain text on the clipboard; **Copy Markdown** copies the source.
- **Files and images** up to 100 MB, stored in their own Docker volume. Images are scaled down to 1024 px, and their metadata (such as GPS) is removed.
- **Optional end-to-end encryption** for each message: the browser encrypts the text and attachments with a passphrase (PBKDF2-SHA256, 600,000 rounds → AES-GCM) that the server never receives.
- **Expiry** from 5 minutes to 10 years.
- **Abuse protection:** rate limits, automatic IP blocks that get longer each time, an allowlist, and an optional country filter through [ip2country](https://github.com/somik123/ip2country).
- **Admin area:** topics (empty ones are flagged), files, messages with their IPs, blocks, activity, logs and the active settings. Optional TOTP second factor.

The server is one Go program (SQLite, no outside services), with the Vue frontend built into it. The image is about 20 MB, has no shell, and runs as a non-root user.

## Run it

Every setting is in [docker-compose.yml](docker-compose.yml), already set to its default. Set at least `PUBLIC_URL` and the admin login, then:

```sh
docker compose up -d
```

Data lives in three named volumes: `quickshare_db` (the database and the generated secret key), `quickshare_files` (uploads) and `quickshare_logs`.

The app is published on port 8080 of the host (change the left number under `ports` to use another). Put it behind your HTTPS reverse proxy, which connects to `http://<host IP>:8080`. The port serves plain HTTP, so the host should sit in a private network, with only the proxy reachable from the internet.

To try it on your own machine over plain HTTP, turn on `DEV_ENV` with the dev file:

```sh
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d     # http://localhost:8080
```

To build from source instead of pulling the image, add `-f docker-compose.build.yml` and `--build`.

### Admin login

Set `ADMIN_USERNAME` and `ADMIN_PASSWORD` in `docker-compose.yml`. It is better to store a hash than the password itself:

```sh
docker run --rm -i somik123/quick-share hash-password      # type the password, then Enter
```

In `docker-compose.yml`, write **each `$` in the hash as `$$`**, because Compose treats `$` as a variable: `ADMIN_PASSWORD: '$$argon2id$$v=19$$...'`.

The admin password, TOTP secret and `SECRET_KEY` then live in your `docker-compose.yml`, so keep the server's copy of that file private.

For a second factor, `docker run --rm somik123/quick-share totp-setup` prints a secret for `ADMIN_TOTP_SECRET` and a link to add to an authenticator app.

### nginx

```nginx
location / {
    proxy_pass http://<host IP>:8080;       # the published port
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 110m;              # at least MAX_FILE_MB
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

All settings are environment variables, set in the `environment` section of [docker-compose.yml](docker-compose.yml). It lists every one with its default and what it does; an empty value also means the default. The admin area shows the active values, with secrets hidden.

Notes:

- Encryption and the formatted **Copy** need HTTPS or `localhost`, because browsers only allow them there. Over plain HTTP the app still works, but the Encrypt button is off.
- Anyone who guesses the name of a topic with no password can read it. Set `REQUIRE_TOPIC_PASSWORD=true` to make passwords required for new topics.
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
