package bedrock

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"

	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

// What the client does with a packet: it shows it (draws it, plays it or keeps
// it in the state), it only answers it, or it ignores it for a reason.
type coverage uint8

const (
	shown coverage = iota + 1
	answered
	ignored
)

func (c coverage) String() string { return [...]string{"missing", "shown", "answered", "ignored"}[c] }

type cover struct {
	how coverage
	why string
}

const (
	byConnection = "the connection answers it while joining"
	clientSends  = "only a client sends it"
	education    = "Education Edition only"
)

// packetCoverage has an entry for every packet a server can send. A test
// compares it with gophertunnel's pool and with what receive handles.
var packetCoverage = map[uint32]cover{
	packet.IDLogin:                             {ignored, clientSends},
	packet.IDPlayStatus:                        {shown, ""},
	packet.IDServerToClientHandshake:           {answered, byConnection},
	packet.IDClientToServerHandshake:           {ignored, clientSends},
	packet.IDDisconnect:                        {shown, ""},
	packet.IDResourcePacksInfo:                 {answered, byConnection},
	packet.IDResourcePackStack:                 {answered, byConnection},
	packet.IDResourcePackClientResponse:        {ignored, clientSends},
	packet.IDText:                              {shown, ""},
	packet.IDSetTime:                           {shown, ""},
	packet.IDStartGame:                         {answered, byConnection},
	packet.IDAddPlayer:                         {shown, ""},
	packet.IDAddActor:                          {shown, ""},
	packet.IDRemoveActor:                       {shown, ""},
	packet.IDAddItemActor:                      {shown, ""},
	packet.IDServerPlayerPostMovePosition:      {shown, ""},
	packet.IDTakeItemActor:                     {shown, ""},
	packet.IDMoveActorAbsolute:                 {shown, ""},
	packet.IDMovePlayer:                        {shown, ""},
	packet.IDUpdateBlock:                       {shown, ""},
	packet.IDAddPainting:                       {shown, ""},
	packet.IDLevelEvent:                        {shown, ""},
	packet.IDBlockEvent:                        {shown, ""},
	packet.IDActorEvent:                        {shown, ""},
	packet.IDMobEffect:                         {shown, ""},
	packet.IDUpdateAttributes:                  {shown, ""},
	packet.IDInventoryTransaction:              {shown, ""},
	packet.IDMobEquipment:                      {shown, ""},
	packet.IDMobArmourEquipment:                {shown, ""},
	packet.IDInteract:                          {ignored, clientSends},
	packet.IDBlockPickRequest:                  {ignored, clientSends},
	packet.IDActorPickRequest:                  {ignored, clientSends},
	packet.IDPlayerAction:                      {shown, ""},
	packet.IDHurtArmour:                        {shown, ""},
	packet.IDSetActorData:                      {shown, ""},
	packet.IDSetActorMotion:                    {shown, ""},
	packet.IDSetActorLink:                      {shown, ""},
	packet.IDSetHealth:                         {shown, ""},
	packet.IDSetSpawnPosition:                  {shown, ""},
	packet.IDAnimate:                           {shown, ""},
	packet.IDRespawn:                           {answered, ""},
	packet.IDContainerOpen:                     {shown, ""},
	packet.IDContainerClose:                    {shown, ""},
	packet.IDPlayerHotBar:                      {shown, ""},
	packet.IDInventoryContent:                  {shown, ""},
	packet.IDInventorySlot:                     {shown, ""},
	packet.IDContainerSetData:                  {shown, ""},
	packet.IDCraftingData:                      {shown, ""},
	packet.IDGUIDataPickItem:                   {shown, ""},
	packet.IDAdventureSettings:                 {shown, ""},
	packet.IDBlockActorData:                    {shown, ""},
	packet.IDLevelChunk:                        {shown, ""},
	packet.IDSetCommandsEnabled:                {shown, ""},
	packet.IDSetDifficulty:                     {shown, ""},
	packet.IDChangeDimension:                   {answered, ""},
	packet.IDSetPlayerGameType:                 {shown, ""},
	packet.IDPlayerList:                        {shown, ""},
	packet.IDSimpleEvent:                       {shown, ""},
	packet.IDEvent:                             {ignored, "telemetry, a client shows nothing for it"},
	packet.IDSpawnExperienceOrb:                {shown, ""},
	packet.IDClientBoundMapItemData:            {shown, ""},
	packet.IDMapInfoRequest:                    {ignored, clientSends},
	packet.IDRequestChunkRadius:                {ignored, clientSends},
	packet.IDChunkRadiusUpdated:                {shown, ""},
	packet.IDGameRulesChanged:                  {shown, ""},
	packet.IDCamera:                            {ignored, education},
	packet.IDBossEvent:                         {shown, ""},
	packet.IDShowCredits:                       {shown, ""},
	packet.IDAvailableCommands:                 {shown, ""},
	packet.IDCommandRequest:                    {ignored, clientSends},
	packet.IDCommandBlockUpdate:                {ignored, clientSends},
	packet.IDCommandOutput:                     {shown, ""},
	packet.IDUpdateTrade:                       {shown, ""},
	packet.IDUpdateEquip:                       {shown, ""},
	packet.IDResourcePackDataInfo:              {answered, byConnection},
	packet.IDResourcePackChunkData:             {answered, byConnection},
	packet.IDResourcePackChunkRequest:          {ignored, clientSends},
	packet.IDTransfer:                          {answered, ""},
	packet.IDPlaySound:                         {shown, ""},
	packet.IDStopSound:                         {shown, ""},
	packet.IDSetTitle:                          {shown, ""},
	packet.IDAddBehaviourTree:                  {ignored, "an unused string"},
	packet.IDStructureBlockUpdate:              {ignored, clientSends},
	packet.IDShowStoreOffer:                    {shown, ""},
	packet.IDPurchaseReceipt:                   {ignored, clientSends},
	packet.IDPlayerSkin:                        {shown, ""},
	packet.IDSubClientLogin:                    {ignored, clientSends},
	packet.IDAutomationClientConnect:           {ignored, "would connect this player to another program"},
	packet.IDSetLastHurtBy:                     {shown, ""},
	packet.IDBookEdit:                          {ignored, clientSends},
	packet.IDNPCRequest:                        {ignored, clientSends},
	packet.IDPhotoTransfer:                     {ignored, education},
	packet.IDModalFormRequest:                  {shown, ""},
	packet.IDModalFormResponse:                 {ignored, clientSends},
	packet.IDServerSettingsRequest:             {ignored, clientSends},
	packet.IDServerSettingsResponse:            {shown, ""},
	packet.IDShowProfile:                       {shown, ""},
	packet.IDSetDefaultGameType:                {shown, ""},
	packet.IDRemoveObjective:                   {shown, ""},
	packet.IDSetDisplayObjective:               {shown, ""},
	packet.IDSetScore:                          {shown, ""},
	packet.IDLabTable:                          {ignored, education},
	packet.IDUpdateBlockSynced:                 {shown, ""},
	packet.IDMoveActorDelta:                    {shown, ""},
	packet.IDSetScoreboardIdentity:             {shown, ""},
	packet.IDSetLocalPlayerAsInitialised:       {ignored, clientSends},
	packet.IDUpdateSoftEnum:                    {shown, ""},
	packet.IDNetworkStackLatency:               {answered, ""},
	packet.IDScriptCustomEvent:                 {shown, ""},
	packet.IDSpawnParticleEffect:               {shown, ""},
	packet.IDAvailableActorIdentifiers:         {shown, ""},
	packet.IDNetworkChunkPublisherUpdate:       {shown, ""},
	packet.IDBiomeDefinitionList:               {shown, ""},
	packet.IDLevelSoundEvent:                   {shown, ""},
	packet.IDLevelEventGeneric:                 {shown, ""},
	packet.IDLecternUpdate:                     {ignored, clientSends},
	packet.IDClientCacheStatus:                 {ignored, clientSends},
	packet.IDOnScreenTextureAnimation:          {shown, ""},
	packet.IDMapCreateLockedCopy:               {ignored, clientSends},
	packet.IDStructureTemplateDataRequest:      {ignored, clientSends},
	packet.IDStructureTemplateDataResponse:     {ignored, "answers a structure export, which this client never asks for"},
	packet.IDClientCacheBlobStatus:             {ignored, clientSends},
	packet.IDClientCacheMissResponse:           {ignored, "this client turns the blob cache off"},
	packet.IDEducationSettings:                 {ignored, education},
	packet.IDEmote:                             {shown, ""},
	packet.IDMultiPlayerSettings:               {ignored, clientSends},
	packet.IDSettingsCommand:                   {ignored, clientSends},
	packet.IDAnvilDamage:                       {ignored, clientSends},
	packet.IDCompletedUsingItem:                {shown, ""},
	packet.IDNetworkSettings:                   {answered, byConnection},
	packet.IDPlayerAuthInput:                   {ignored, clientSends},
	packet.IDCreativeContent:                   {shown, ""},
	packet.IDPlayerEnchantOptions:              {shown, ""},
	packet.IDItemStackRequest:                  {ignored, clientSends},
	packet.IDItemStackResponse:                 {shown, ""},
	packet.IDPlayerArmourDamage:                {shown, ""},
	packet.IDCodeBuilder:                       {ignored, education},
	packet.IDUpdatePlayerGameType:              {shown, ""},
	packet.IDEmoteList:                         {ignored, clientSends},
	packet.IDPositionTrackingDBServerBroadcast: {shown, ""},
	packet.IDPositionTrackingDBClientRequest:   {ignored, clientSends},
	packet.IDDebugInfo:                         {ignored, "does nothing in a normal client"},
	packet.IDPacketViolationWarning:            {ignored, clientSends},
	packet.IDMotionPredictionHints:             {shown, ""},
	packet.IDAnimateEntity:                     {shown, ""},
	packet.IDCameraShake:                       {shown, ""},
	packet.IDPlayerFog:                         {shown, ""},
	packet.IDCorrectPlayerMovePrediction:       {shown, ""},
	packet.IDItemRegistry:                      {shown, ""},
	packet.IDFilterText:                        {shown, ""},
	packet.IDClientBoundDebugRenderer:          {shown, ""},
	packet.IDSyncActorProperty:                 {shown, ""},
	packet.IDSimulationType:                    {shown, ""},
	packet.IDNPCDialogue:                       {shown, ""},
	packet.IDEducationResourceURI:              {ignored, education},
	packet.IDCreatePhoto:                       {ignored, education},
	packet.IDUpdateSubChunkBlocks:              {shown, ""},
	packet.IDPhotoInfoRequest:                  {ignored, clientSends},
	packet.IDSubChunk:                          {shown, ""},
	packet.IDSubChunkRequest:                   {ignored, clientSends},
	packet.IDClientStartItemCooldown:           {shown, ""},
	packet.IDScriptMessage:                     {shown, ""},
	packet.IDCodeBuilderSource:                 {ignored, education},
	packet.IDTickingAreasLoadStatus:            {shown, ""},
	packet.IDDimensionData:                     {shown, ""},
	packet.IDAgentAction:                       {ignored, education},
	packet.IDChangeMobProperty:                 {shown, ""},
	packet.IDLessonProgress:                    {ignored, education},
	packet.IDRequestAbility:                    {ignored, clientSends},
	packet.IDRequestPermissions:                {ignored, clientSends},
	packet.IDToastRequest:                      {shown, ""},
	packet.IDUpdateAbilities:                   {shown, ""},
	packet.IDUpdateAdventureSettings:           {shown, ""},
	packet.IDDeathInfo:                         {shown, ""},
	packet.IDEditorNetwork:                     {ignored, "the world editor's own messages"},
	packet.IDFeatureRegistry:                   {ignored, "for clients that generate terrain, this one does not"},
	packet.IDServerStats:                       {shown, ""},
	packet.IDRequestNetworkSettings:            {ignored, clientSends},
	packet.IDGameTestRequest:                   {ignored, "for the game test tool"},
	packet.IDGameTestResults:                   {ignored, "for the game test tool"},
	packet.IDUpdateClientInputLocks:            {shown, ""},
	packet.IDClientCheatAbility:                {shown, ""},
	packet.IDCameraPresets:                     {shown, ""},
	packet.IDUnlockedRecipes:                   {shown, ""},
	packet.IDCameraInstruction:                 {shown, ""},
	packet.IDTrimData:                          {shown, ""},
	packet.IDOpenSign:                          {shown, ""},
	packet.IDAgentAnimation:                    {ignored, education},
	packet.IDRefreshEntitlements:               {ignored, "asks for the account's purchases, a test player has none"},
	packet.IDPlayerToggleCrafterSlotRequest:    {ignored, clientSends},
	packet.IDSetPlayerInventoryOptions:         {shown, ""},
	packet.IDSetHud:                            {shown, ""},
	packet.IDAwardAchievement:                  {shown, ""},
	packet.IDClientBoundCloseForm:              {shown, ""},
	packet.IDServerBoundLoadingScreen:          {ignored, clientSends},
	packet.IDJigsawStructureData:               {ignored, "for clients that generate terrain, this one does not"},
	packet.IDCurrentStructureFeature:           {shown, ""},
	packet.IDServerBoundDiagnostics:            {ignored, clientSends},
	packet.IDCameraAimAssist:                   {shown, ""},
	packet.IDContainerRegistryCleanup:          {shown, ""},
	packet.IDMovementEffect:                    {shown, ""},
	packet.IDCameraAimAssistPresets:            {shown, ""},
	packet.IDClientCameraAimAssist:             {shown, ""},
	packet.IDClientMovementPredictionSync:      {ignored, clientSends},
	packet.IDUpdateClientOptions:               {ignored, clientSends},
	packet.IDPlayerVideoCapture:                {shown, ""},
	packet.IDPlayerUpdateEntityOverrides:       {shown, ""},
	packet.IDPlayerLocation:                    {shown, ""},
	packet.IDClientBoundControlSchemeSet:       {shown, ""},
	packet.IDPrimitiveShapes:                   {shown, ""},
	packet.IDServerBoundPackSettingChange:      {ignored, clientSends},
	packet.IDGraphicsOverrideParameter:         {shown, ""},
	packet.IDClientBoundDataDrivenUIShowScreen: {shown, ""},
	packet.IDClientBoundDataDrivenUICloseScreen: {
		shown, ""},
	packet.IDClientBoundDataDrivenUIReload:          {shown, ""},
	packet.IDClientBoundTextureShift:                {shown, ""},
	packet.IDVoxelShapes:                            {shown, ""},
	packet.IDCameraSpline:                           {shown, ""},
	packet.IDCameraAimAssistActorPriority:           {shown, ""},
	packet.IDClientBoundDataStore:                   {shown, ""},
	packet.IDLocatorBar:                             {shown, ""},
	packet.IDSyncWorldClocks:                        {shown, ""},
	packet.IDClientBoundAttributeLayerSync:          {shown, ""},
	packet.IDServerStoreInfo:                        {shown, ""},
	packet.IDServerPresenceInfo:                     {shown, ""},
	packet.IDClientboundUpdateSoundData:             {shown, ""},
	packet.IDSendPartyDestinationCookie:             {ignored, "for members of a party, a test player has none"},
	packet.IDSetPlayerFurnaceOptions:                {shown, ""},
	packet.IDRecordStarted:                          {shown, ""},
	packet.IDClientboundMatchmakingState:            {shown, ""},
	packet.IDClientboundStonecutterSetRecipe:        {shown, ""},
	packet.IDSetPassengerOfBlock:                    {shown, ""},
	packet.IDClientboundPlayAudioContent:            {shown, ""},
	packet.IDChat:                                   {shown, ""},
	packet.IDClientboundOnlineMusicPlaybackResponse: {shown, ""},
	packet.IDClientboundMusicPlaybackFailure:        {shown, ""},
	packet.IDVirtualContainerOpen:                   {shown, ""},
	packet.IDVirtualContainerClose:                  {shown, ""},
}

func packetName(pk packet.Packet) string {
	if u, ok := pk.(*packet.Unknown); ok {
		return fmt.Sprintf("unknown:%d", u.PacketID)
	}
	return strings.TrimPrefix(fmt.Sprintf("%T", pk), "*packet.")
}

var serverPacketNames = func() map[uint32]string {
	names := map[uint32]string{}
	for id, pk := range packet.NewServerPool() {
		names[id] = packetName(pk())
	}
	return names
}()

// The packets that the connection handles by itself while the player joins. A
// client sends none of them, so the tap need not know a packet's direction.
var connectionPackets = map[uint32]bool{
	packet.IDPlayStatus: true, packet.IDServerToClientHandshake: true, packet.IDDisconnect: true,
	packet.IDResourcePacksInfo: true, packet.IDResourcePackStack: true, packet.IDStartGame: true,
	packet.IDResourcePackDataInfo: true, packet.IDResourcePackChunkData: true, packet.IDNetworkSettings: true,
	packet.IDItemRegistry: true, packet.IDChunkRadiusUpdated: true, packet.IDDimensionData: true, packet.IDVoxelShapes: true,
}

// The tap sees what never reaches ReadPacket: the packets of the login, the
// reason of a disconnect, and packets that could not be decoded.
type tap struct {
	mu         sync.Mutex
	counts     map[uint32]int
	errors     []string
	disconnect *packet.Disconnect
	// subPacks are the sub packs that the server chose, by the pack's id.
	subPacks map[string]string
}

func newTap() *tap { return &tap{counts: map[uint32]int{}} }

const maxPacketErrors = 32

func (t *tap) packet(h packet.Header, payload []byte, _, _ net.Addr) {
	if !connectionPackets[h.PacketID] {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.counts[h.PacketID]++
	defer func() { _ = recover() }()
	r := protocol.NewReader(bytes.NewBuffer(payload), 0, true)
	switch h.PacketID {
	case packet.IDDisconnect:
		pk := &packet.Disconnect{}
		pk.Marshal(r)
		t.disconnect = pk
	case packet.IDResourcePackStack:
		pk := &packet.ResourcePackStack{}
		pk.Marshal(r)
		t.subPacks = map[string]string{}
		for _, p := range pk.TexturePacks[:min(len(pk.TexturePacks), 1024)] {
			t.subPacks[p.UUID] = clip(p.SubPackName, 256)
		}
	}
}

func (t *tap) chosenSubPacks() map[string]string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.subPacks
}

func (t *tap) reason() *packet.Disconnect {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.disconnect
}

// The connection reports a packet it cannot decode only to its log.
func (t *tap) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelError }
func (t *tap) WithAttrs([]slog.Attr) slog.Handler               { return t }
func (t *tap) WithGroup(string) slog.Handler                    { return t }
func (t *tap) Handle(_ context.Context, r slog.Record) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.errors) < maxPacketErrors {
		t.errors = append(t.errors, clip(r.Message, 300))
	}
	return nil
}

// packetState tells how often each packet came, and which of them this client
// does nothing with.
func (s *session) packetState() object {
	counts := maps.Clone(s.packets)
	if counts == nil {
		counts = map[string]int{}
	}
	errors := []string{}
	if s.tap != nil {
		s.tap.mu.Lock()
		for id, n := range s.tap.counts {
			counts[serverPacketNames[id]] += n
		}
		errors = append(errors, s.tap.errors...)
		s.tap.mu.Unlock()
	}
	unhandled := []string{}
	for name := range counts {
		if coverageByName[name].how != shown && coverageByName[name].how != answered {
			unhandled = append(unhandled, name)
		}
	}
	slices.Sort(unhandled)
	return object{"received": counts, "ignored": unhandled, "errors": errors}
}

var coverageByName = func() map[string]cover {
	out := map[string]cover{}
	for id, c := range packetCoverage {
		out[serverPacketNames[id]] = c
	}
	return out
}()

// coverageTable is the whole table, for scripts that want the reasons.
func coverageTable() []object {
	out := make([]object, 0, len(packetCoverage))
	for _, name := range slices.Sorted(maps.Keys(coverageByName)) {
		c := coverageByName[name]
		row := object{"packet": name, "coverage": c.how.String()}
		if c.why != "" {
			row["reason"] = c.why
		}
		out = append(out, row)
	}
	return out
}

// clip bounds a string from the server without cutting a character in half.
func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && text[limit]&0xc0 == 0x80 {
		limit--
	}
	return text[:limit]
}
