//! Wire ids that the vendored azalea had wrong for Minecraft 26.3 (see patches/azalea/0002-player-action-26.3-ids.diff).

use azalea::buf::AzBuf;
use azalea::protocol::packets::game::s_player_action::Action;

fn id(action: Action) -> u8 {
    let mut bytes = Vec::new();
    action.azalea_write(&mut bytes).unwrap();
    assert_eq!(bytes.len(), 1);
    bytes[0]
}

/// The order of `ServerboundPlayerActionPacket.Action` in the 26.3 server jar: a finished dig must say STOP (3), not
/// ABORT, or the server never breaks the block.
#[test]
fn player_actions_use_the_26_3_ids() {
    assert_eq!(id(Action::StartDestroyBlock), 0);
    assert_eq!(id(Action::ChangeDestroyDirection), 1);
    assert_eq!(id(Action::AbortDestroyBlock), 2);
    assert_eq!(id(Action::StopDestroyBlock), 3);
    assert_eq!(id(Action::DropAllItems), 4);
    assert_eq!(id(Action::DropItem), 5);
    assert_eq!(id(Action::ReleaseUseItem), 6);
    assert_eq!(id(Action::SwapItemWithOffhand), 7);
    assert_eq!(id(Action::Stab), 8);
}
