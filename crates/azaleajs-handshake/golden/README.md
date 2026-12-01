# Golden vectors

`handshake.json` is written by the Java library (`handshake/core`). Tested by `crates/azaleajs-handshake/tests/golden.rs` and `handshake/core/src/test/java/dev/azaleajs/handshake/HandshakeGoldenTest.java`; the Java test also fails if the file differs from what the generator writes now.

| Section | Contents |
| --- | --- |
| `signed` | Secret, username, time and the address a bot sends; each must encode, parse and verify, and a changed signature, username or time must be rejected |
| `plain` | Addresses without a token |
| `malformed` | Something after the delimiter that is not a token, and the reason `parse` gives |
| `rejected` | Tokens that parse but fail `verify` at `nowMillis`, and the reason |

Regenerate after a deliberate format change:

```sh
cd handshake && ./gradlew :core:goldenVectors
```
