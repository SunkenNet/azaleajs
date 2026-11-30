// The v1 bot handshake, for a script that connects a bot of its own somewhere the command line's secret does not
// reach: the server address a bot sends in its handshake packet (the host, a 0x01 byte, then the token), signed with
// `secret` (hex or base64). A Client or Player takes `handshakeSecret` in its options and signs its own; this is the
// same token.
import { native } from 'azaleajs:runtime';

export function handshakeHost(secret, host, username) {
  return native.handshakeHost(String(secret), String(host), String(username));
}
