# HTTPS

Optional: without HTTPS, your passwords go through the network unencrypted. A reverse proxy like Caddy, Traefik or nginx in front of
PXEChamp adds it.

- Leave port 7930 of PXEChamp open and do not redirect it. Your machines boot from there and cannot use HTTPS.
- Turn on WebSockets, pass on the `Host` header and allow uploads of any size, for your ISOs (nginx: `client_max_body_size 0` and `proxy_request_buffering off`).
- PXEChamp needs its own name. A path like `/pxechamp/` does not work.

Coming in the next version: HTTPS without a proxy, and logging in with Authelia, Authentik and others.

## The QR codes

Enter your HTTPS address in the settings under **Address of the web UI**, and the QR codes use it.
