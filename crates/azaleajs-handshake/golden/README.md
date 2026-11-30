# Golden vectors

`handshake.json` is written by the Java library (`handshake/core`), and both implementations test against it:
`crates/azaleajs-handshake/tests/golden.rs` and `handshake/core/src/test/java/dev/azaleajs/handshake/HandshakeGoldenTest.java`.
The Java test also fails if the file differs from what the generator writes now.

- `signed`: a secret, username and time, and the server address a bot sends. Each must encode, parse and verify;
  the tests also check that a changed signature, username or time is rejected.
- `plain`: addresses without a token.
- `malformed`: addresses with something after the delimiter that is not a token, and the reason `parse` gives.
- `rejected`: tokens that parse but fail `verify` at `nowMillis`, and the reason.

Regenerate after a deliberate change to the format:

```sh
cd handshake && ./gradlew :core:goldenVectors
```
