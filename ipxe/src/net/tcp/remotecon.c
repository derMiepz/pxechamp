/*
 * A console over TCP, by PXEChamp: what iPXE prints goes to the server, the
 * keys that come back count as pressed at the machine. It is off until the
 * setting "remote" holds the URL to ask for:
 *
 *   set remote http://192.168.1.2/client/console?mac=${netX/mac}
 *
 * It never waits for a server: without one the machine works as before, and tries
 * again every few seconds. Only before iPXE hands over to a system, or leaves, it waits
 * until the server has the last words, a tenth of a second at most (console_flush). The server must close when we do, else the start of a
 * system waits a second for it (tcp_shutdown).
 *
 * This program is free software; you can redistribute it and/or modify it under
 * the terms of the GNU General Public License as published by the Free Software
 * Foundation; either version 2 of the License, or any later version.
 */

FILE_LICENCE ( GPL2_OR_LATER );
FILE_SECBOOT ( PERMITTED ); /* it only prints and presses keys, see README.md */

#include <stdlib.h>
#include <string.h>
#include <byteswap.h>
#include <ipxe/console.h>
#include <ipxe/init.h>
#include <ipxe/iobuf.h>
#include <ipxe/open.h>
#include <ipxe/process.h>
#include <ipxe/retry.h>
#include <ipxe/settings.h>
#include <ipxe/socket.h>
#include <ipxe/tcpip.h>
#include <ipxe/timer.h>
#include <ipxe/uri.h>
#include <ipxe/xfer.h>

/** Output kept: a new connection gets it again, so the server has the screen */
#define LOG_LEN 8192
#define RECONNECT ( 5 * TICKS_PER_SEC )

static char *url;
static char *output; /* allocated with the first URL */
static unsigned int written, sent; /* bytes so far, the place is modulo LOG_LEN */
static char keys[32];
static unsigned int keys_in, keys_out;
static int greeted;

static void remote_expired ( struct retry_timer *timer, int over );
static struct retry_timer reconnect = TIMER_INIT ( remote_expired );

static int remote_deliver ( struct interface *intf __unused,
			    struct io_buffer *iobuf,
			    struct xfer_metadata *meta __unused ) {
	char *data;

	for ( data = iobuf->data ; data < ( char * ) iobuf->tail ; data++ ) {
		if ( ( keys_in - keys_out ) < sizeof ( keys ) )
			keys[ keys_in++ % sizeof ( keys ) ] = *data;
	}
	free_iob ( iobuf );
	return 0;
}

static void remote_close ( struct interface *intf, int rc ) {
	intf_restart ( intf, rc );
	start_timer_fixed ( &reconnect, RECONNECT );
}

static struct interface_operation remote_operations[] = {
	INTF_OP ( xfer_deliver, struct interface *, remote_deliver ),
	INTF_OP ( intf_close, struct interface *, remote_close ),
};
static struct interface_descriptor remote_desc =
	INTF_DESC_PURE ( remote_operations );
static struct interface remote = INTF_INIT ( remote_desc );

static void remote_expired ( struct retry_timer *timer __unused,
			     int over __unused ) {
	struct sockaddr_tcpip server;
	struct uri *uri;
	int rc = -1;

	greeted = 0;
	sent = ( ( written > LOG_LEN ) ? ( written - LOG_LEN ) : 0 );
	uri = parse_uri ( url );
	if ( uri && uri->host ) {
		memset ( &server, 0, sizeof ( server ) );
		server.st_port = htons ( uri_port ( uri, 80 ) );
		rc = xfer_open_named_socket ( &remote, SOCK_STREAM,
					      ( struct sockaddr * ) &server,
					      uri->host, NULL );
	}
	uri_put ( uri );
	if ( rc != 0 )
		remote_close ( &remote, rc );
}

/** Send what fits, whenever iPXE is idle or waits for something */
static void remote_step ( struct process *process __unused ) {
	size_t offset = ( sent % LOG_LEN );
	size_t len = ( written - sent );
	size_t window;
	char *path;

	if ( ( ! url ) || ( greeted && ! len ) )
		return;
	window = xfer_window ( &remote );
	if ( ( ! window ) || timer_running ( &reconnect ) )
		return;
	if ( ! greeted ) {
		greeted = 1;
		path = strstr ( url, "//" );
		path = ( path ? strchr ( ( path + 2 ), '/' ) : NULL );
		xfer_printf ( &remote, "GET %s&cols=%d&rows=%d HTTP/1.1\r\n"
			      "Host: pxechamp\r\nConnection: Upgrade\r\n"
			      "Upgrade: ipxe-console\r\n\r\n",
			      ( path ? path : "/?" ), console_width,
			      console_height );
		return;
	}
	if ( len > ( LOG_LEN - offset ) )
		len = ( LOG_LEN - offset );
	if ( len > window )
		len = window;
	if ( len > 1024 )
		len = 1024;
	sent += len; /* first: a failure may start over */
	xfer_deliver_raw ( &remote, ( output + offset ), len );
}
PERMANENT_PROCESS ( remote_process, remote_step );

/** Called by image_exec(): what comes then has no use for the network of iPXE */
void console_flush ( void ) {
	unsigned long start = currticks();

	while ( url && greeted && ( ! timer_running ( &reconnect ) ) &&
		( ( written != sent ) || ( ! xfer_window ( &remote ) ) ) &&
		( ( currticks() - start ) < ( TICKS_PER_SEC / 10 ) ) )
		step();
}

/** Back to the firmware, as for the local disk */
static void remote_shutdown ( int booting ) {
	if ( ! booting )
		console_flush();
}

/** Its shutdown comes before that of TCP (STARTUP_LATE) */
struct startup_fn remote_startup_fn __startup_fn ( 04 ) = {
	.name = "remote",
	.shutdown = remote_shutdown,
};

static void remote_putchar ( int character ) {
	output[ written++ % LOG_LEN ] = character;
	if ( ( written - sent ) > LOG_LEN )
		sent = ( written - LOG_LEN );
}

static int remote_iskey ( void ) {
	return ( keys_in != keys_out );
}

static int remote_getchar ( void ) {
	return ( ( unsigned char ) keys[ keys_out++ % sizeof ( keys ) ] );
}

struct console_driver remote_console __console_driver = {
	.putchar = remote_putchar,
	.getchar = remote_getchar,
	.iskey = remote_iskey,
	.disabled = CONSOLE_DISABLED,
	.usage = CONSOLE_USAGE_ALL,
};

const struct setting remote_setting __setting ( SETTING_MISC, remote ) = {
	.name = "remote",
	.description = "Remote console",
	.type = &setting_type_string,
};

/** Called after every change of any setting */
static int remote_apply ( void ) {
	char *new;

	fetch_string_setting_copy ( NULL, &remote_setting, &new );
	if ( ( new && url ) ? ( strcmp ( new, url ) == 0 ) : ( new == url ) ) {
		free ( new );
		return 0;
	}
	free ( url );
	url = new;
	if ( ! output )
		output = malloc ( LOG_LEN );
	stop_timer ( &reconnect );
	intf_restart ( &remote, 0 );
	remote_console.disabled = ( ( url && output ) ? 0 : CONSOLE_DISABLED );
	if ( ! remote_console.disabled )
		start_timer_nodelay ( &reconnect );
	return 0;
}

struct settings_applicator remote_applicator __settings_applicator = {
	.apply = remote_apply,
};
