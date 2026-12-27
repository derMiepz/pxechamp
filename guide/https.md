# HTTPS

Without HTTPS, your passwords go through the network unencrypted. Put a reverse proxy in front of PXEChamp. With Caddy it looks
like this:

```text
pxechamp.home.arpa {
	tls /etc/caddy/pxechamp.crt /etc/caddy/pxechamp.key
	reverse_proxy 192.168.1.10:7930
}
```

- Leave port 7930 of PXEChamp open and do not redirect it. Your machines boot from there and cannot use HTTPS.
- Another proxy? Turn on WebSockets, pass on the `Host` header and allow uploads of any size, for your ISOs (nginx: `client_max_body_size 0` and `proxy_request_buffering off`).
- PXEChamp needs its own name. A path like `/pxechamp/` does not work.

## The QR codes

Enter your HTTPS address in the settings under **Address of the web UI**, and the QR codes use it.
