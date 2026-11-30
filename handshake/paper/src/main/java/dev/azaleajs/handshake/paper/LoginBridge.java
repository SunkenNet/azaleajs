package dev.azaleajs.handshake.paper;

import dev.azaleajs.handshake.HandshakeGate;
import io.netty.channel.Channel;
import io.netty.channel.ChannelPipeline;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.lang.reflect.RecordComponent;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import net.kyori.adventure.key.Key;
import org.slf4j.Logger;

/**
 * The server internals the plugin reaches by reflection, all looked up in {@link #resolve} so a Paper build without one
 * of them fails there, before any connection is touched.
 *
 * <p>Paper decides between Mojang and offline login in {@code ServerLoginPacketListenerImpl.handleHello}, on the
 * server-wide {@code usesAuthentication()}. For a verified bot, {@link #loginOffline} runs that method's offline branch
 * for its connection alone: the offline profile ({@code createOfflineProfile}), the pre-login events
 * ({@code callPlayerPreLoginEvents}, so bans, whitelists and other plugins still see the login) and
 * {@code startClientVerification}, on a thread of its own as Paper's authenticator pool does. The server's tick then
 * finishes the login as for any offline player.
 */
final class LoginBridge {

    /** The name {@code Connection} has in the channel pipeline. */
    private static final String PACKET_HANDLER = "packet_handler";
    static final String HANDLER_NAME = "azaleajs_handshake";
    private static final Key LISTENER_KEY = Key.key("azaleajs", "handshake");

    private final Logger log;
    private final ExecutorService logins = Executors.newThreadPerTaskExecutor(
            Thread.ofVirtual().name("azaleajs-handshake-login-", 0).factory());

    private final Class<?> intentionPacket;
    private final Method intentionHostName;
    private final RecordComponent[] intentionComponents;
    private final Constructor<?> intentionConstructor;
    private final Class<?> helloPacket;
    private final Method helloName;
    private final Method helloProfileId;
    private final Method connectionListener;
    private final Class<?> loginListener;
    private final Field loginState;
    private final Field requestedUsername;
    private final Field requestedUuid;
    private final Method createOfflineProfile;
    private final Method callPreLoginEvents;
    private final Method startClientVerification;
    private final Method disconnect;
    private final Class<?> listenerHolder;
    private final Class<?> listenerInterface;

    private LoginBridge(ClassLoader server, Logger log) throws ReflectiveOperationException {
        this.log = log;
        intentionPacket = Class.forName("net.minecraft.network.protocol.handshake.ClientIntentionPacket", false, server);
        intentionHostName = intentionPacket.getMethod("hostName");
        intentionComponents = intentionPacket.getRecordComponents();
        Class<?>[] types = new Class<?>[intentionComponents.length];
        for (int i = 0; i < types.length; i++) {
            types[i] = intentionComponents[i].getType();
        }
        intentionConstructor = intentionPacket.getDeclaredConstructor(types);
        intentionConstructor.setAccessible(true);

        helloPacket = Class.forName("net.minecraft.network.protocol.login.ServerboundHelloPacket", false, server);
        helloName = helloPacket.getMethod("name");
        helloProfileId = helloPacket.getMethod("profileId");

        Class<?> connection = Class.forName("net.minecraft.network.Connection", false, server);
        connectionListener = connection.getMethod("getPacketListener");

        loginListener = Class.forName("net.minecraft.server.network.ServerLoginPacketListenerImpl", false, server);
        loginState = accessible(loginListener.getDeclaredField("state"));
        requestedUsername = accessible(loginListener.getDeclaredField("requestedUsername"));
        requestedUuid = accessible(loginListener.getDeclaredField("requestedUuid"));
        createOfflineProfile = accessible(loginListener.getDeclaredMethod("createOfflineProfile", String.class));
        Class<?> profile = createOfflineProfile.getReturnType();
        callPreLoginEvents = accessible(loginListener.getDeclaredMethod("callPlayerPreLoginEvents", profile));
        startClientVerification = accessible(loginListener.getDeclaredMethod("startClientVerification", profile));
        disconnect = loginListener.getMethod("disconnect", String.class);

        listenerHolder = Class.forName("io.papermc.paper.network.ChannelInitializeListenerHolder", false, server);
        listenerInterface = Class.forName("io.papermc.paper.network.ChannelInitializeListener", false, server);
    }

    static LoginBridge resolve(ClassLoader server, Logger log) throws ReflectiveOperationException {
        return new LoginBridge(server, log);
    }

    /** Puts {@link BotHandshakeHandler} on every connection the server accepts from now on. */
    void install(HandshakeGate gate) throws ReflectiveOperationException {
        Object listener = Proxy.newProxyInstance(listenerInterface.getClassLoader(), new Class<?>[] {listenerInterface},
                (proxy, method, args) -> switch (method.getName()) {
                    case "afterInitChannel" -> {
                        attach((Channel) args[0], gate);
                        yield null;
                    }
                    case "hashCode" -> System.identityHashCode(proxy);
                    case "equals" -> proxy == args[0];
                    case "toString" -> "azaleajs-handshake channel listener";
                    default -> throw new UnsupportedOperationException(method.getName());
                });
        listenerHolder.getMethod("addListener", Key.class, listenerInterface).invoke(null, LISTENER_KEY, listener);
    }

    void uninstall() {
        try {
            listenerHolder.getMethod("removeListener", Key.class).invoke(null, LISTENER_KEY);
        } catch (ReflectiveOperationException e) {
            log.warn("Could not remove the channel listener", e);
        }
        logins.shutdown();
    }

    private void attach(Channel channel, HandshakeGate gate) {
        ChannelPipeline pipeline = channel.pipeline();
        if (pipeline.get(PACKET_HANDLER) == null) {
            return;
        }
        pipeline.addBefore(PACKET_HANDLER, HANDLER_NAME, new BotHandshakeHandler(this, gate, log));
    }

    boolean isIntention(Object packet) {
        return intentionPacket.isInstance(packet);
    }

    boolean isHello(Object packet) {
        return helloPacket.isInstance(packet);
    }

    String hostName(Object intention) {
        return (String) invoke(intentionHostName, intention);
    }

    /** The same handshake with the token cut off, so the server sees (and logs, and routes by) the real host. */
    Object withHostName(Object intention, String hostName) {
        Object[] values = new Object[intentionComponents.length];
        for (int i = 0; i < values.length; i++) {
            Method accessor = intentionComponents[i].getAccessor();
            values[i] = accessor.equals(intentionHostName) ? hostName : invoke(accessor, intention);
        }
        try {
            return intentionConstructor.newInstance(values);
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException(e);
        }
    }

    String helloName(Object hello) {
        return (String) invoke(helloName, hello);
    }

    /**
     * Starts the offline login of a verified bot on its connection. Returns false, doing nothing, when the connection
     * is not where a hello belongs (the server's own handling then refuses the packet).
     */
    boolean loginOffline(Object connection, Object hello) {
        Object listener = invoke(connectionListener, connection);
        if (!loginListener.isInstance(listener)) {
            return false;
        }
        try {
            if (!"HELLO".equals(((Enum<?>) loginState.get(listener)).name())) {
                return false;
            }
            String name = helloName(hello);
            requestedUuid.set(listener, (UUID) invoke(helloProfileId, hello));
            requestedUsername.set(listener, name);
            logins.execute(() -> verify(listener, name));
            return true;
        } catch (IllegalAccessException e) {
            throw new IllegalStateException(e);
        }
    }

    private void verify(Object listener, String name) {
        try {
            Object profile = createOfflineProfile.invoke(listener, name);
            profile = callPreLoginEvents.invoke(listener, profile);
            startClientVerification.invoke(listener, profile);
            log.info("Admitted bot {} in offline mode.", name);
        } catch (InvocationTargetException | IllegalAccessException | RuntimeException e) {
            Throwable cause = e instanceof InvocationTargetException target ? target.getCause() : e;
            log.warn("Exception verifying bot {}", name, cause);
            try {
                disconnect.invoke(listener, "Failed to verify username!");
            } catch (ReflectiveOperationException ignored) {
                // The connection is gone or the listener moved on; nothing left to close.
            }
        }
    }

    private static Object invoke(Method method, Object target) {
        try {
            return method.invoke(target);
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException(method.getName(), e);
        }
    }

    private static <T extends java.lang.reflect.AccessibleObject> T accessible(T member) {
        member.setAccessible(true);
        return member;
    }
}
