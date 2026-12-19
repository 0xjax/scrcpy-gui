import android.app.ActivityOptions;
import android.app.Application;
import android.app.Instrumentation;
import android.app.KeyguardManager;
import android.app.Notification;
import android.app.PendingIntent;
import android.app.RemoteInput;
import android.content.AttributionSource;
import android.content.ComponentName;
import android.content.Context;
import android.content.ContextWrapper;
import android.content.Intent;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.content.res.Resources;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.drawable.Drawable;
import android.media.AudioAttributes;
import android.media.MediaMetadata;
import android.media.session.MediaController;
import android.media.session.MediaSessionManager;
import android.media.session.PlaybackState;
import android.net.Uri;
import android.os.Binder;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.Parcel;
import android.os.PowerManager;
import android.os.RemoteException;
import android.os.SystemClock;
import android.service.notification.StatusBarNotification;
import android.system.Os;
import android.util.Base64;
import android.util.DisplayMetrics;

import java.io.BufferedReader;
import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.lang.reflect.InvocationHandler;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.zip.CRC32;

public final class IconHelper {
    private static final int ICON_SIZE = 192;
    private static final int SHELL_UID = 2000;
    private static final int WAKE_LOCK_SCREEN_BRIGHT = 0x0000000a;
    private static final int DISPLAY_POWER_MODE_OFF = 0;
    private static final int DISPLAY_POWER_MODE_NORMAL = 2;
    private static final int KEEP_UNLOCKED_DEFAULT_SECONDS = 10800;
    private static final int KEEP_UNLOCKED_MAX_SECONDS = 10800;
    private static final String SHELL_PKG = "com.android.shell";
    private static final String LISTENER_INTERFACE = "android.service.notification.INotificationListener";

    public static void main(String[] args) {
        if (args == null || args.length == 0) {
            System.exit(0);
            return;
        }
        try {
            Looper.prepareMainLooper();
            Context ctx = createShellContext();

            String cmd = args[0];
            if ("--notif-probe".equals(cmd)) {
                runNotifProbe();
                System.exit(0);
                return;
            }
            if ("--notif-dismiss".equals(cmd)) {
                runNotifDismiss(Arrays.copyOfRange(args, 1, args.length));
                System.exit(0);
                return;
            }
            if ("--notif-action".equals(cmd)) {
                runNotifAction(ctx, Arrays.copyOfRange(args, 1, args.length));
                System.exit(0);
                return;
            }
            if ("--keep-unlocked".equals(cmd)) {
                runKeepUnlocked(ctx, Arrays.copyOfRange(args, 1, args.length));
                System.exit(0);
                return;
            }
            if ("--display-power".equals(cmd)) {
                runDisplayPower(ctx, Arrays.copyOfRange(args, 1, args.length));
                System.exit(0);
                return;
            }
            if ("--media-probe".equals(cmd)) {
                runMediaProbe(ctx);
                System.exit(0);
                return;
            }
            if ("--media-watch".equals(cmd)) {
                runMediaWatch(ctx);
                System.exit(0);
                return;
            }

            PackageManager pm = ctx.getPackageManager();

            for (String pkg : args) {
                if (pkg == null || pkg.isEmpty()) {
                    continue;
                }
                try {
                    Drawable d = loadAppIcon(pm, pkg);
                    if (d == null) {
                        System.out.println("ERR:" + pkg + ":null drawable");
                        continue;
                    }
                    Bitmap bmp = Bitmap.createBitmap(ICON_SIZE, ICON_SIZE, Bitmap.Config.ARGB_8888);
                    Canvas canvas = new Canvas(bmp);
                    d.setBounds(0, 0, ICON_SIZE, ICON_SIZE);
                    d.draw(canvas);
                    ByteArrayOutputStream baos = new ByteArrayOutputStream();
                    bmp.compress(Bitmap.CompressFormat.PNG, 100, baos);
                    bmp.recycle();
                    String b64 = Base64.encodeToString(baos.toByteArray(), Base64.NO_WRAP);
                    System.out.println("ICON:" + pkg + ":" + b64);
                } catch (Throwable t) {
                    System.out.println("ERR:" + pkg + ":" + t.getClass().getSimpleName() + ":" + t.getMessage());
                }
            }
        } catch (Throwable t) {
            System.err.println("FATAL:" + t.getClass().getName() + ":" + t.getMessage());
            t.printStackTrace(System.err);
            System.exit(1);
        }
        System.exit(0);
    }

    private static Throwable unwrap(Throwable t) {
        while (t instanceof InvocationTargetException && ((InvocationTargetException) t).getCause() != null) {
            t = ((InvocationTargetException) t).getCause();
        }
        return t;
    }

    private static String errText(Throwable t) {
        Throwable u = unwrap(t);
        return u.getClass().getSimpleName() + ":" + String.valueOf(u.getMessage());
    }

    private static Object getSystemServiceStub(String serviceName, String stubClassName) throws Exception {
        Class<?> smClass = Class.forName("android.os.ServiceManager");
        Method getService = smClass.getMethod("getService", String.class);
        IBinder binder = (IBinder) getService.invoke(null, serviceName);
        if (binder == null) {
            return null;
        }
        Class<?> stubClass = Class.forName(stubClassName);
        Method asInterface = stubClass.getMethod("asInterface", IBinder.class);
        return asInterface.invoke(null, binder);
    }

    private static Object createNotificationListenerProxy(Class<?> listenerClass) {
        final Binder stubBinder = new Binder() {
            @Override
            public String getInterfaceDescriptor() {
                return LISTENER_INTERFACE;
            }

            @Override
            protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
                if (code == INTERFACE_TRANSACTION) {
                    if (reply != null) {
                        reply.writeString(LISTENER_INTERFACE);
                    }
                    return true;
                }
                return true;
            }
        };
        return Proxy.newProxyInstance(
                listenerClass.getClassLoader(),
                new Class<?>[]{listenerClass},
                new InvocationHandler() {
                    @Override
                    public Object invoke(Object proxy, Method method, Object[] mArgs) {
                        String name = method.getName();
                        if ("asBinder".equals(name)) {
                            return stubBinder;
                        }
                        if ("equals".equals(name)) {
                            return proxy == (mArgs != null && mArgs.length > 0 ? mArgs[0] : null);
                        }
                        if ("hashCode".equals(name)) {
                            return System.identityHashCode(proxy);
                        }
                        if ("toString".equals(name)) {
                            return "ScrcpyNotifListener";
                        }
                        Class<?> ret = method.getReturnType();
                        if (ret == boolean.class) {
                            return Boolean.FALSE;
                        }
                        if (ret == int.class) {
                            return Integer.valueOf(0);
                        }
                        if (ret == long.class) {
                            return Long.valueOf(0L);
                        }
                        return null;
                    }
                }
        );
    }

    private static boolean registerListener(Object nm, Class<?> listenerClass, Object listener) throws Exception {
        ComponentName cn = new ComponentName(SHELL_PKG, "ScrcpyNotifBridge");
        for (Method m : nm.getClass().getMethods()) {
            if (!"registerListener".equals(m.getName())) {
                continue;
            }
            Class<?>[] pt = m.getParameterTypes();
            if (pt.length == 3 && pt[0].isAssignableFrom(listenerClass) && pt[1] == ComponentName.class && pt[2] == int.class) {
                m.invoke(nm, listener, cn, Integer.valueOf(0));
                return true;
            }
        }
        return false;
    }

    private static void unregisterListener(Object nm, Class<?> listenerClass, Object listener) {
        if (nm == null || listener == null) {
            return;
        }
        try {
            for (Method m : nm.getClass().getMethods()) {
                if (!"unregisterListener".equals(m.getName())) {
                    continue;
                }
                Class<?>[] pt = m.getParameterTypes();
                if (pt.length == 2 && pt[0].isAssignableFrom(listenerClass) && pt[1] == int.class) {
                    m.invoke(nm, listener, Integer.valueOf(0));
                    return;
                }
                if (pt.length == 1 && pt[0].isAssignableFrom(listenerClass)) {
                    m.invoke(nm, listener);
                    return;
                }
            }
        } catch (Throwable ignored) {
        }
    }

    @SuppressWarnings("unchecked")
    private static List<StatusBarNotification> fetchActiveFromListener(Object nm, Class<?> listenerClass, Object listener, String[] keys) throws Exception {
        Object res = null;
        boolean invoked = false;
        for (Method m : nm.getClass().getMethods()) {
            if (!"getActiveNotificationsFromListener".equals(m.getName())) {
                continue;
            }
            Class<?>[] pt = m.getParameterTypes();
            if (pt.length == 3 && pt[0].isAssignableFrom(listenerClass) && pt[1] == String[].class && pt[2] == int.class) {
                res = m.invoke(nm, listener, keys, Integer.valueOf(0));
                invoked = true;
                break;
            }
            if (pt.length == 2 && pt[0].isAssignableFrom(listenerClass) && pt[1] == String[].class) {
                res = m.invoke(nm, listener, keys);
                invoked = true;
                break;
            }
        }
        if (!invoked) {
            throw new NoSuchMethodException("getActiveNotificationsFromListener");
        }
        List<StatusBarNotification> out = new ArrayList<StatusBarNotification>();
        if (res == null) {
            return out;
        }
        if (res instanceof StatusBarNotification[]) {
            for (StatusBarNotification sbn : (StatusBarNotification[]) res) {
                if (sbn != null) {
                    out.add(sbn);
                }
            }
            return out;
        }
        if (res instanceof List<?>) {
            for (Object item : (List<?>) res) {
                if (item instanceof StatusBarNotification) {
                    out.add((StatusBarNotification) item);
                }
            }
            return out;
        }
        Method getList = res.getClass().getMethod("getList");
        Object listObj = getList.invoke(res);
        if (listObj instanceof List<?>) {
            for (Object item : (List<?>) listObj) {
                if (item instanceof StatusBarNotification) {
                    out.add((StatusBarNotification) item);
                }
            }
        }
        return out;
    }

    private static boolean hasStatusBarClearMethod(Object sb) {
        if (sb == null) {
            return false;
        }
        for (Method m : sb.getClass().getMethods()) {
            if ("onNotificationClear".equals(m.getName())) {
                return true;
            }
        }
        return false;
    }

    private static boolean clearViaStatusBar(Object sb, String key) {
        if (sb == null || key == null || key.isEmpty()) {
            return false;
        }
        String[] parts = key.split("\\|", -1);
        int userId = 0;
        String pkg = "";
        String tag = null;
        int id = 0;
        if (parts.length >= 2) {
            try {
                userId = Integer.parseInt(parts[0]);
            } catch (Throwable ignored) {
            }
            pkg = parts[1];
        }
        if (parts.length >= 4) {
            try {
                id = Integer.parseInt(parts[2]);
            } catch (Throwable ignored) {
            }
            if (!"null".equals(parts[3]) && !parts[3].isEmpty()) {
                tag = parts[3];
            }
        }
        Object visibility = null;
        try {
            Class<?> nvClass = Class.forName("com.android.internal.statusbar.NotificationVisibility");
            Method obtain = nvClass.getMethod("obtain", String.class, int.class, int.class, boolean.class);
            visibility = obtain.invoke(null, key, Integer.valueOf(0), Integer.valueOf(1), Boolean.TRUE);
        } catch (Throwable ignored) {
        }

        for (Method m : sb.getClass().getMethods()) {
            if (!"onNotificationClear".equals(m.getName())) {
                continue;
            }
            Class<?>[] pt = m.getParameterTypes();
            try {
                // Common AOSP signatures:
                // (String pkg, int userId, String key, int dismissalSurface, int dismissalSentiment, NotificationVisibility nv)
                // (String pkg, String tag, int id, int userId, String key, int dismissalSurface, int dismissalSentiment, NotificationVisibility nv)
                if (pt.length == 6 && pt[0] == String.class && pt[1] == int.class && pt[2] == String.class
                        && pt[3] == int.class && pt[4] == int.class) {
                    if (pt[5].getName().endsWith("NotificationVisibility") && visibility == null) {
                        continue;
                    }
                    m.invoke(sb, pkg, Integer.valueOf(userId), key, Integer.valueOf(3), Integer.valueOf(1), visibility);
                    return true;
                }
                if (pt.length == 8 && pt[0] == String.class && pt[1] == String.class && pt[2] == int.class
                        && pt[3] == int.class && pt[4] == String.class && pt[5] == int.class && pt[6] == int.class) {
                    if (pt[7].getName().endsWith("NotificationVisibility") && visibility == null) {
                        continue;
                    }
                    m.invoke(sb, pkg, tag, Integer.valueOf(id), Integer.valueOf(userId), key, Integer.valueOf(3), Integer.valueOf(1), visibility);
                    return true;
                }
            } catch (Throwable ignored) {
            }
        }
        return false;
    }

    private static void runNotifProbe() {
        Object nm = null;
        Class<?> listenerClass = null;
        Object listener = null;
        try {
            nm = getSystemServiceStub("notification", "android.app.INotificationManager$Stub");
            listenerClass = Class.forName(LISTENER_INTERFACE);
            listener = createNotificationListenerProxy(listenerClass);
            if (nm == null || !registerListener(nm, listenerClass, listener)) {
                System.out.println("PROBE:LISTENER_ERR:registerListener unavailable");
            } else {
                List<StatusBarNotification> list = fetchActiveFromListener(nm, listenerClass, listener, null);
                int withActions = 0;
                for (StatusBarNotification sbn : list) {
                    Notification n = sbn.getNotification();
                    if (n != null && n.actions != null && n.actions.length > 0) {
                        withActions++;
                    }
                }
                System.out.println("PROBE:LISTENER_OK:" + list.size());
                System.out.println("PROBE:SBN_ACTIONS_SAMPLE:" + withActions);
            }
        } catch (Throwable t) {
            System.out.println("PROBE:LISTENER_ERR:" + errText(t));
        } finally {
            unregisterListener(nm, listenerClass, listener);
        }

        try {
            Object sb = getSystemServiceStub("statusbar", "com.android.internal.statusbar.IStatusBarService$Stub");
            System.out.println("PROBE:STATUSBAR_CLEAR:" + hasStatusBarClearMethod(sb));
        } catch (Throwable t) {
            System.out.println("PROBE:STATUSBAR_CLEAR:false:" + errText(t));
        }
    }

    private static void runNotifDismiss(String[] keys) {
        if (keys == null || keys.length == 0) {
            System.out.println("OK:DISMISS:0");
            return;
        }
        Object nm = null;
        Class<?> listenerClass = null;
        Object listener = null;
        boolean listenerDismissed = false;
        int count = 0;
        String lastErr = "";

        try {
            nm = getSystemServiceStub("notification", "android.app.INotificationManager$Stub");
            listenerClass = Class.forName(LISTENER_INTERFACE);
            listener = createNotificationListenerProxy(listenerClass);
            if (nm != null && registerListener(nm, listenerClass, listener)) {
                Method cancelBatch = null;
                Method cancelSingle = null;
                Method cancelByPkgTagId = null;
                for (Method m : nm.getClass().getMethods()) {
                    Class<?>[] pt = m.getParameterTypes();
                    if ("cancelNotificationsFromListener".equals(m.getName()) && pt.length == 2
                            && pt[0].isAssignableFrom(listenerClass) && pt[1] == String[].class) {
                        cancelBatch = m;
                    } else if ("cancelNotificationFromListener".equals(m.getName()) && pt.length == 2
                            && pt[0].isAssignableFrom(listenerClass) && pt[1] == String.class) {
                        cancelSingle = m;
                    } else if ("cancelNotificationFromListener".equals(m.getName()) && pt.length == 4
                            && pt[0].isAssignableFrom(listenerClass) && pt[1] == String.class
                            && pt[2] == String.class && pt[3] == int.class) {
                        cancelByPkgTagId = m;
                    }
                }
                if (cancelBatch != null) {
                    cancelBatch.invoke(nm, listener, keys);
                    count = keys.length;
                    listenerDismissed = true;
                } else if (cancelSingle != null) {
                    for (String k : keys) {
                        if (k != null && !k.isEmpty()) {
                            cancelSingle.invoke(nm, listener, k);
                            count++;
                        }
                    }
                    listenerDismissed = count > 0;
                } else if (cancelByPkgTagId != null) {
                    for (String k : keys) {
                        if (k == null || k.isEmpty()) {
                            continue;
                        }
                        String[] parts = k.split("\\|", -1);
                        if (parts.length >= 4) {
                            String pkg = parts[1];
                            int id = Integer.parseInt(parts[2]);
                            String tag = ("null".equals(parts[3]) || parts[3].isEmpty()) ? null : parts[3];
                            cancelByPkgTagId.invoke(nm, listener, pkg, tag, Integer.valueOf(id));
                            count++;
                        }
                    }
                    listenerDismissed = count > 0;
                }
            }
        } catch (Throwable t) {
            lastErr = errText(t);
        } finally {
            unregisterListener(nm, listenerClass, listener);
        }

        if (listenerDismissed) {
            System.out.println("OK:DISMISS:" + count);
            return;
        }

        try {
            Object sb = getSystemServiceStub("statusbar", "com.android.internal.statusbar.IStatusBarService$Stub");
            int sbCount = 0;
            for (String k : keys) {
                if (clearViaStatusBar(sb, k)) {
                    sbCount++;
                }
            }
            if (sbCount > 0) {
                System.out.println("OK:DISMISS:" + sbCount);
                return;
            }
        } catch (Throwable t) {
            if (lastErr.isEmpty()) {
                lastErr = errText(t);
            }
        }

        if (lastErr.isEmpty()) {
            lastErr = "unsupported";
        }
        System.out.println("ERR:DISMISS:" + lastErr);
    }

    private static void runNotifAction(Context ctx, String[] args) {
        if (args.length < 2) {
            System.out.println("ERR:ACTION:missing arguments");
            return;
        }
        String key = args[0];
        int actionIndex;
        try {
            actionIndex = Integer.parseInt(args[1]);
        } catch (Throwable t) {
            System.out.println("ERR:ACTION:invalid index");
            return;
        }

        Object nm = null;
        Class<?> listenerClass = null;
        Object listener = null;
        Notification.Action targetAction = null;
        try {
            nm = getSystemServiceStub("notification", "android.app.INotificationManager$Stub");
            listenerClass = Class.forName(LISTENER_INTERFACE);
            listener = createNotificationListenerProxy(listenerClass);
            if (nm == null || !registerListener(nm, listenerClass, listener)) {
                System.out.println("ERR:ACTION:registerListener unavailable");
                return;
            }
            List<StatusBarNotification> list = fetchActiveFromListener(nm, listenerClass, listener, new String[]{key});
            StatusBarNotification matched = null;
            for (StatusBarNotification sbn : list) {
                if (key.equals(sbn.getKey())) {
                    matched = sbn;
                    break;
                }
            }
            if (matched == null) {
                list = fetchActiveFromListener(nm, listenerClass, listener, null);
                for (StatusBarNotification sbn : list) {
                    if (key.equals(sbn.getKey())) {
                        matched = sbn;
                        break;
                    }
                }
            }
            if (matched == null || matched.getNotification() == null) {
                System.out.println("ERR:NOT_FOUND");
                return;
            }
            Notification.Action[] actions = matched.getNotification().actions;
            if (actions == null || actionIndex < 0 || actionIndex >= actions.length || actions[actionIndex] == null) {
                System.out.println("ERR:NO_ACTION");
                return;
            }
            targetAction = actions[actionIndex];
        } catch (Throwable t) {
            System.out.println("ERR:ACTION:" + errText(t));
            return;
        } finally {
            unregisterListener(nm, listenerClass, listener);
        }

        RemoteInput[] remoteInputs = targetAction.getRemoteInputs();
        if (remoteInputs != null) {
            for (RemoteInput ri : remoteInputs) {
                if (ri != null && ri.getAllowFreeFormInput()) {
                    System.out.println("ERR:REMOTE_INPUT");
                    return;
                }
            }
        }
        PendingIntent pi = targetAction.actionIntent;
        if (pi == null) {
            System.out.println("ERR:NO_INTENT");
            return;
        }
        try {
            if (pi.isActivity() && Build.VERSION.SDK_INT >= 34) {
                try {
                    ActivityOptions ao = ActivityOptions.makeBasic();
                    Method setBg = ActivityOptions.class.getMethod("setPendingIntentBackgroundActivityStartMode", int.class);
                    setBg.invoke(ao, Integer.valueOf(1));
                    Bundle optsBundle = ao.toBundle();
                    pi.send(ctx, 0, null, null, null, null, optsBundle);
                    System.out.println("OK:ACTION");
                    return;
                } catch (Throwable ignored) {
                }
            }
            pi.send();
            System.out.println("OK:ACTION");
        } catch (Throwable t) {
            System.out.println("ERR:ACTION:" + errText(t));
        }
    }

    private static void runDisplayPower(Context ctx, String[] args) {
        if (args == null || args.length == 0 || args[0] == null) {
            System.out.println("ERR:DISPLAY_POWER:invalid mode");
            System.out.flush();
            return;
        }
        String modeStr = args[0].trim().toLowerCase();
        int mode;
        if ("off".equals(modeStr)) {
            mode = DISPLAY_POWER_MODE_OFF;
        } else if ("on".equals(modeStr)) {
            mode = DISPLAY_POWER_MODE_NORMAL;
        } else {
            System.out.println("ERR:DISPLAY_POWER:invalid mode");
            System.out.flush();
            return;
        }

        try {
            if (ctx != null) {
                PowerManager pm = (PowerManager) ctx.getSystemService(Context.POWER_SERVICE);
                KeyguardManager km = (KeyguardManager) ctx.getSystemService(Context.KEYGUARD_SERVICE);
                if (isDeviceLockedOrAsleep(pm, km)) {
                    System.out.println("ERR:DEVICE_LOCKED");
                    System.out.flush();
                    return;
                }
            }
            Class<?> scClass = Class.forName("android.view.SurfaceControl");
            Method setPower = scClass.getMethod("setDisplayPowerMode", IBinder.class, int.class);
            List<IBinder> tokens = getPhysicalDisplayTokens(scClass);
            if (tokens.isEmpty()) {
                System.out.println("ERR:DISPLAY_POWER:no physical display token");
                System.out.flush();
                return;
            }
            int applied = 0;
            String lastErr = "";
            for (IBinder token : tokens) {
                if (token == null) {
                    continue;
                }
                try {
                    setPower.invoke(null, token, Integer.valueOf(mode));
                    applied++;
                } catch (Throwable t) {
                    lastErr = errText(t);
                }
            }
            if (applied == 0) {
                System.out.println("ERR:DISPLAY_POWER:" + (lastErr.isEmpty() ? "setDisplayPowerMode failed" : lastErr));
                System.out.flush();
                return;
            }
            if (mode == DISPLAY_POWER_MODE_NORMAL && ctx != null) {
                PowerManager pm = (PowerManager) ctx.getSystemService(Context.POWER_SERVICE);
                if (pm != null && !pm.isInteractive()) {
                    System.out.println("ERR:DEVICE_LOCKED");
                    System.out.flush();
                    return;
                }
            }
            System.out.println("OK:DISPLAY_POWER:" + modeStr + ":" + applied);
            System.out.flush();
        } catch (Throwable t) {
            System.out.println("ERR:DISPLAY_POWER:" + errText(t));
            System.out.flush();
        }
    }

    private static List<IBinder> getPhysicalDisplayTokens(Class<?> scClass) {
        List<IBinder> tokens = new ArrayList<IBinder>();

        // Android 10-13: SurfaceControl.getPhysicalDisplayIds() + getPhysicalDisplayToken(long)
        collectPhysicalTokensFromClass(scClass, tokens);
        if (!tokens.isEmpty()) {
            return tokens;
        }

        // Android 14+ (API 34+): com.android.server.display.DisplayControl from SYSTEMSERVERCLASSPATH
        try {
            Class<?> clfClass = Class.forName("com.android.internal.os.ClassLoaderFactory");
            Method createClassLoader = clfClass.getDeclaredMethod(
                    "createClassLoader",
                    String.class,
                    String.class,
                    String.class,
                    ClassLoader.class,
                    int.class,
                    boolean.class,
                    String.class
            );
            String classpath = Os.getenv("SYSTEMSERVERCLASSPATH");
            if (classpath == null || classpath.isEmpty()) {
                classpath = "/system/framework/services.jar";
            }
            ClassLoader serverLoader = (ClassLoader) createClassLoader.invoke(
                    null,
                    classpath,
                    null,
                    null,
                    ClassLoader.getSystemClassLoader(),
                    Integer.valueOf(0),
                    Boolean.TRUE,
                    null
            );
            Class<?> dcClass = serverLoader.loadClass("com.android.server.display.DisplayControl");
            Method loadLibrary0 = Runtime.class.getDeclaredMethod("loadLibrary0", Class.class, String.class);
            loadLibrary0.setAccessible(true);
            loadLibrary0.invoke(Runtime.getRuntime(), dcClass, "android_servers");
            collectPhysicalTokensFromClass(dcClass, tokens);
            if (!tokens.isEmpty()) {
                return tokens;
            }
        } catch (Throwable ignored) {
        }

        // Legacy fallback: SurfaceControl.getInternalDisplayToken() -> getBuiltInDisplay(0)
        try {
            Method getInternal = scClass.getMethod("getInternalDisplayToken");
            Object token = getInternal.invoke(null);
            if (token instanceof IBinder) {
                tokens.add((IBinder) token);
                return tokens;
            }
        } catch (Throwable ignored) {
        }
        try {
            Method getBuiltIn = scClass.getMethod("getBuiltInDisplay", int.class);
            Object token = getBuiltIn.invoke(null, Integer.valueOf(0));
            if (token instanceof IBinder) {
                tokens.add((IBinder) token);
            }
        } catch (Throwable ignored) {
        }
        return tokens;
    }

    private static void collectPhysicalTokensFromClass(Class<?> cls, List<IBinder> out) {
        if (cls == null) {
            return;
        }
        try {
            Method getIds = cls.getMethod("getPhysicalDisplayIds");
            Method getToken = cls.getMethod("getPhysicalDisplayToken", long.class);
            Object idsObj = getIds.invoke(null);
            if (idsObj instanceof long[]) {
                long[] ids = (long[]) idsObj;
                for (long id : ids) {
                    Object tokObj = getToken.invoke(null, Long.valueOf(id));
                    if (tokObj instanceof IBinder) {
                        out.add((IBinder) tokObj);
                    }
                }
            }
        } catch (Throwable ignored) {
        }
    }

    private static boolean isDeviceLockedOrAsleep(PowerManager pm, KeyguardManager km) {
        if (pm != null && !pm.isInteractive()) {
            return true;
        }
        return km != null && (km.isDeviceLocked() || km.isKeyguardLocked());
    }

    private static void runKeepUnlocked(Context ctx, String[] args) {
        int seconds = KEEP_UNLOCKED_DEFAULT_SECONDS;
        if (args != null && args.length > 0 && args[0] != null) {
            try {
                seconds = Integer.parseInt(args[0].trim());
            } catch (NumberFormatException ignored) {
            }
        }
        if (seconds < 60) {
            seconds = 60;
        } else if (seconds > KEEP_UNLOCKED_MAX_SECONDS) {
            seconds = KEEP_UNLOCKED_MAX_SECONDS;
        }

        PowerManager pm = (PowerManager) ctx.getSystemService(Context.POWER_SERVICE);
        if (pm == null) {
            System.out.println("ERR:NO_POWER_MANAGER");
            System.out.flush();
            return;
        }
        KeyguardManager km = (KeyguardManager) ctx.getSystemService(Context.KEYGUARD_SERVICE);
        if (isDeviceLockedOrAsleep(pm, km)) {
            System.out.println("ERR:DEVICE_LOCKED");
            System.out.flush();
            return;
        }

        PowerManager.WakeLock wl = pm.newWakeLock(WAKE_LOCK_SCREEN_BRIGHT, "ScrcpyApps:KeepUnlocked");
        wl.setReferenceCounted(false);
        long holdMs = seconds * 1000L;
        wl.acquire(holdMs + 5000L);
        System.out.println("OK:KEEP_UNLOCKED:" + seconds);
        System.out.flush();

        final Thread mainThread = Thread.currentThread();
        Thread stdinWatcher = new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    while (System.in.read() != -1) {
                        // Any explicit input or EOF signals early release.
                        break;
                    }
                } catch (Throwable ignored) {
                }
                mainThread.interrupt();
            }
        }, "KeepUnlockedStdin");
        stdinWatcher.setDaemon(true);
        stdinWatcher.start();

        boolean lockedRelease = false;
        long deadlineMs = System.currentTimeMillis() + holdMs;
        try {
            while (true) {
                long remainingMs = deadlineMs - System.currentTimeMillis();
                if (remainingMs <= 0L) {
                    break;
                }
                Thread.sleep(Math.min(1000L, remainingMs));
                if (isDeviceLockedOrAsleep(pm, km)) {
                    lockedRelease = true;
                    break;
                }
            }
        } catch (InterruptedException ignored) {
        } finally {
            try {
                if (wl.isHeld()) {
                    wl.release();
                }
            } catch (Throwable ignored) {
            }
            System.out.println(lockedRelease ? "OK:LOCKED_RELEASED" : "OK:RELEASED");
            System.out.flush();
        }
    }

    private static final int MEDIA_ART_MAX_DIM = 256;

    private static void ensureMediaFrameworkInitialized() {
        String[] initClasses = new String[]{
                "android.media.MediaFrameworkPlatformInitializer",
                "android.media.MediaFrameworkInitializer"
        };
        Object mgr = null;
        Class<?> mgrCls = null;
        try {
            mgrCls = Class.forName("android.media.MediaServiceManager");
            Constructor<?> ctor = mgrCls.getDeclaredConstructor();
            ctor.setAccessible(true);
            mgr = ctor.newInstance();
        } catch (Throwable ignored) {
            return;
        }
        for (String clsName : initClasses) {
            try {
                Class<?> initCls = Class.forName(clsName);
                Method getMgr = initCls.getDeclaredMethod("getMediaServiceManager");
                getMgr.setAccessible(true);
                if (getMgr.invoke(null) != null) {
                    continue;
                }
                Method setMgr = initCls.getDeclaredMethod("setMediaServiceManager", mgrCls);
                setMgr.setAccessible(true);
                setMgr.invoke(null, mgr);
            } catch (Throwable ignored) {
            }
        }
    }

    private static MediaSessionManager obtainMediaSessionManager(Context ctx) {
        ensureMediaFrameworkInitialized();
        return (MediaSessionManager) ctx.getSystemService(Context.MEDIA_SESSION_SERVICE);
    }

    private static void runMediaProbe(Context ctx) {
        try {
            MediaSessionManager msm = obtainMediaSessionManager(ctx);
            if (msm == null) {
                System.out.println("ERR:MEDIA:no media_session service");
                System.out.flush();
                return;
            }
            List<MediaController> controllers = msm.getActiveSessions(null);
            MediaController selected = selectPrimaryMediaController(controllers);
            MediaWatchState st = new MediaWatchState(ctx);
            st.emitSnapshot(selected, true);
        } catch (Throwable t) {
            System.out.println("ERR:MEDIA:" + errText(t));
            System.out.flush();
        }
    }

    private static void runMediaWatch(final Context ctx) {
        final MediaSessionManager msm;
        try {
            msm = obtainMediaSessionManager(ctx);
            if (msm == null) {
                System.out.println("ERR:MEDIA:no media_session service");
                System.out.flush();
                return;
            }
        } catch (Throwable t) {
            System.out.println("ERR:MEDIA:" + errText(t));
            System.out.flush();
            return;
        }

        final Looper mainLooper = Looper.getMainLooper();
        final Handler mainHandler = new Handler(mainLooper);
        final MediaWatchState state = new MediaWatchState(ctx);

        final MediaSessionManager.OnActiveSessionsChangedListener sessionsListener =
                new MediaSessionManager.OnActiveSessionsChangedListener() {
                    @Override
                    public void onActiveSessionsChanged(List<MediaController> controllers) {
                        state.updateControllers(controllers, mainHandler);
                    }
                };

        try {
            List<MediaController> initial = msm.getActiveSessions(null);
            msm.addOnActiveSessionsChangedListener(sessionsListener, null, mainHandler);
            System.out.println("OK:MEDIA_WATCH");
            System.out.flush();
            state.updateControllers(initial, mainHandler);
        } catch (Throwable t) {
            System.out.println("ERR:MEDIA:" + errText(t));
            System.out.flush();
            return;
        }

        final Runnable periodicReconcile = new Runnable() {
            @Override
            public void run() {
                try {
                    List<MediaController> list = msm.getActiveSessions(null);
                    state.updateControllers(list, mainHandler);
                } catch (Throwable ignored) {
                }
                mainHandler.postDelayed(this, 15000L);
            }
        };
        mainHandler.postDelayed(periodicReconcile, 15000L);

        Thread stdinThread = new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    BufferedReader br = new BufferedReader(new InputStreamReader(System.in, "UTF-8"));
                    String line;
                    while ((line = br.readLine()) != null) {
                        final String cmdLine = line.trim();
                        if (cmdLine.isEmpty()) {
                            continue;
                        }
                        if ("CMD:QUIT".equals(cmdLine)) {
                            break;
                        }
                        mainHandler.post(new Runnable() {
                            @Override
                            public void run() {
                                state.handleCommand(cmdLine, msm, mainHandler);
                            }
                        });
                    }
                } catch (Throwable ignored) {
                }
                mainHandler.post(new Runnable() {
                    @Override
                    public void run() {
                        mainHandler.removeCallbacks(periodicReconcile);
                        try {
                            msm.removeOnActiveSessionsChangedListener(sessionsListener);
                        } catch (Throwable ignored) {
                        }
                        state.clearCallbacks();
                        mainLooper.quitSafely();
                    }
                });
            }
        }, "MediaWatchStdin");
        stdinThread.setDaemon(true);
        stdinThread.start();

        Looper.loop();
    }

    private static final class MediaWatchState {
        private final Context ctx;
        private final Map<String, String> appLabelCache = new HashMap<String, String>();
        private final List<MediaController> watched = new ArrayList<MediaController>();
        private final List<MediaController.Callback> watchedCallbacks = new ArrayList<MediaController.Callback>();
        private MediaController primary;
        private String lastEmittedJson = "";
        private String lastEmittedArtHash = "";

        MediaWatchState(Context ctx) {
            this.ctx = ctx;
        }

        void clearCallbacks() {
            for (int i = 0; i < watched.size(); i++) {
                try {
                    watched.get(i).unregisterCallback(watchedCallbacks.get(i));
                } catch (Throwable ignored) {
                }
            }
            watched.clear();
            watchedCallbacks.clear();
            primary = null;
        }

        void updateControllers(List<MediaController> controllers, final Handler handler) {
            List<MediaController> filtered = new ArrayList<MediaController>();
            if (controllers != null) {
                for (MediaController ctrl : controllers) {
                    if (ctrl != null && !isIgnoredMediaController(ctrl)) {
                        filtered.add(ctrl);
                    }
                }
            }
            if (sameControllerTokens(watched, filtered)) {
                reselectAndEmit(false);
                return;
            }
            clearCallbacks();
            for (final MediaController ctrl : filtered) {
                MediaController.Callback cb = new MediaController.Callback() {
                    @Override
                    public void onPlaybackStateChanged(PlaybackState state) {
                        reselectAndEmit(false);
                    }

                    @Override
                    public void onMetadataChanged(MediaMetadata metadata) {
                        reselectAndEmit(false);
                    }

                    @Override
                    public void onSessionDestroyed() {
                        reselectAndEmit(false);
                    }
                };
                try {
                    ctrl.registerCallback(cb, handler);
                    watched.add(ctrl);
                    watchedCallbacks.add(cb);
                } catch (Throwable ignored) {
                }
            }
            reselectAndEmit(false);
        }

        private static boolean sameControllerTokens(List<MediaController> a, List<MediaController> b) {
            if (a.size() != b.size()) {
                return false;
            }
            for (int i = 0; i < a.size(); i++) {
                Object ta = a.get(i).getSessionToken();
                Object tb = b.get(i).getSessionToken();
                if (ta == null ? tb != null : !ta.equals(tb)) {
                    return false;
                }
            }
            return true;
        }

        void reselectAndEmit(boolean force) {
            primary = selectPrimaryMediaController(watched);
            emitSnapshot(primary, force);
        }

        void handleCommand(String cmdLine, MediaSessionManager msm, Handler handler) {
            if ("CMD:SYNC".equals(cmdLine)) {
                try {
                    updateControllers(msm.getActiveSessions(null), handler);
                } catch (Throwable ignored) {
                }
                emitSnapshot(primary, true);
                return;
            }
            MediaController target = primary;
            if (target == null) {
                try {
                    List<MediaController> fresh = msm.getActiveSessions(null);
                    target = selectPrimaryMediaController(fresh);
                    if (target != null) {
                        updateControllers(fresh, handler);
                        target = primary;
                    }
                } catch (Throwable ignored) {
                }
            }
            if (target == null) {
                System.out.println("ERR:CMD:NO_SESSION");
                System.out.flush();
                return;
            }
            try {
                MediaController.TransportControls tc = target.getTransportControls();
                if ("CMD:PLAY".equals(cmdLine)) {
                    tc.play();
                } else if ("CMD:PAUSE".equals(cmdLine)) {
                    tc.pause();
                } else if ("CMD:PLAY_PAUSE".equals(cmdLine)) {
                    PlaybackState pb = target.getPlaybackState();
                    int st = pb != null ? pb.getState() : PlaybackState.STATE_NONE;
                    if (st == PlaybackState.STATE_PLAYING || st == PlaybackState.STATE_BUFFERING) {
                        tc.pause();
                    } else {
                        tc.play();
                    }
                } else if ("CMD:NEXT".equals(cmdLine)) {
                    tc.skipToNext();
                } else if ("CMD:PREV".equals(cmdLine)) {
                    tc.skipToPrevious();
                } else if ("CMD:STOP".equals(cmdLine)) {
                    tc.stop();
                } else if (cmdLine.startsWith("CMD:SEEK:")) {
                    long posMs = Long.parseLong(cmdLine.substring("CMD:SEEK:".length()).trim());
                    if (posMs < 0L) {
                        posMs = 0L;
                    }
                    tc.seekTo(posMs);
                } else {
                    System.out.println("ERR:CMD:UNKNOWN");
                    System.out.flush();
                    return;
                }
                System.out.println("OK:" + cmdLine);
                System.out.flush();
            } catch (Throwable t) {
                System.out.println("ERR:CMD:" + errText(t));
                System.out.flush();
            }
        }

        void emitSnapshot(MediaController ctrl, boolean force) {
            if (ctrl == null) {
                String json = "{\"active\":false}";
                if (force || !json.equals(lastEmittedJson)) {
                    lastEmittedJson = json;
                    System.out.println("MEDIA:" + json);
                    System.out.flush();
                }
                return;
            }

            String pkg = safeString(ctrl.getPackageName());
            String appName = resolveAppLabel(pkg);
            PlaybackState pb = ctrl.getPlaybackState();
            MediaMetadata meta = ctrl.getMetadata();

            int pbCode = pb != null ? pb.getState() : PlaybackState.STATE_NONE;
            String stateStr = playbackStateName(pbCode);
            long actions = pb != null ? pb.getActions() : 0L;
            float speed = pb != null ? pb.getPlaybackSpeed() : 1.0f;
            long posMs = computeLivePositionMs(pb);

            String title = "";
            String artist = "";
            String album = "";
            long durationMs = 0L;
            String artHash = "";
            String artB64 = "";

            if (meta != null) {
                title = firstNonEmpty(
                        meta.getString(MediaMetadata.METADATA_KEY_DISPLAY_TITLE),
                        meta.getString(MediaMetadata.METADATA_KEY_TITLE)
                );
                artist = firstNonEmpty(
                        meta.getString(MediaMetadata.METADATA_KEY_ARTIST),
                        meta.getString(MediaMetadata.METADATA_KEY_ALBUM_ARTIST),
                        meta.getString(MediaMetadata.METADATA_KEY_DISPLAY_SUBTITLE),
                        meta.getString(MediaMetadata.METADATA_KEY_WRITER),
                        meta.getString(MediaMetadata.METADATA_KEY_AUTHOR)
                );
                album = firstNonEmpty(
                        meta.getString(MediaMetadata.METADATA_KEY_ALBUM),
                        meta.getString(MediaMetadata.METADATA_KEY_DISPLAY_DESCRIPTION)
                );
                long dur = meta.getLong(MediaMetadata.METADATA_KEY_DURATION);
                if (dur > 0L) {
                    durationMs = dur;
                }
                byte[] artBytes = extractMetadataArtJpeg(ctx, meta);
                if (artBytes != null && artBytes.length > 0) {
                    CRC32 crc = new CRC32();
                    crc.update(artBytes);
                    artHash = Long.toHexString(crc.getValue()) + "-" + artBytes.length;
                    if (force || !artHash.equals(lastEmittedArtHash)) {
                        artB64 = Base64.encodeToString(artBytes, Base64.NO_WRAP);
                    }
                }
            }

            boolean active = pbCode == PlaybackState.STATE_PLAYING
                    || pbCode == PlaybackState.STATE_BUFFERING
                    || pbCode == PlaybackState.STATE_PAUSED
                    || pbCode == PlaybackState.STATE_FAST_FORWARDING
                    || pbCode == PlaybackState.STATE_REWINDING
                    || (!title.isEmpty() && pbCode != PlaybackState.STATE_NONE);

            if (!active) {
                String json = "{\"active\":false}";
                if (force || !json.equals(lastEmittedJson)) {
                    lastEmittedJson = json;
                    System.out.println("MEDIA:" + json);
                    System.out.flush();
                }
                return;
            }

            StringBuilder sb = new StringBuilder(256);
            sb.append("{\"active\":true");
            sb.append(",\"package\":\"").append(escapeJson(pkg)).append("\"");
            sb.append(",\"appName\":\"").append(escapeJson(appName)).append("\"");
            sb.append(",\"state\":\"").append(stateStr).append("\"");
            sb.append(",\"title\":\"").append(escapeJson(title)).append("\"");
            sb.append(",\"artist\":\"").append(escapeJson(artist)).append("\"");
            sb.append(",\"album\":\"").append(escapeJson(album)).append("\"");
            sb.append(",\"durationMs\":").append(durationMs);
            sb.append(",\"positionMs\":").append(posMs);
            sb.append(",\"speed\":").append(Float.isFinite(speed) ? speed : 1.0f);
            sb.append(",\"actions\":").append(actions);
            sb.append(",\"artHash\":\"").append(escapeJson(artHash)).append("\"");
            sb.append("}");
            String json = sb.toString();

            if (!artB64.isEmpty()) {
                lastEmittedArtHash = artHash;
                System.out.println("ART:" + artHash + ":" + artB64);
            }
            if (force || !json.equals(lastEmittedJson)) {
                lastEmittedJson = json;
                System.out.println("MEDIA:" + json);
            }
            System.out.flush();
        }

        private String resolveAppLabel(String pkg) {
            if (pkg.isEmpty()) {
                return "";
            }
            if (appLabelCache.containsKey(pkg)) {
                return appLabelCache.get(pkg);
            }
            String label = "";
            try {
                PackageManager pm = ctx.getPackageManager();
                ApplicationInfo ai = pm.getApplicationInfo(pkg, 0);
                CharSequence cs = pm.getApplicationLabel(ai);
                if (cs != null) {
                    label = cs.toString().trim();
                }
            } catch (Throwable ignored) {
            }
            appLabelCache.put(pkg, label);
            return label;
        }
    }

    private static boolean isIgnoredMediaController(MediaController ctrl) {
        if (ctrl == null) {
            return true;
        }
        String pkg = safeString(ctrl.getPackageName());
        if ("com.android.server.telecom".equals(pkg)) {
            return true;
        }
        try {
            MediaController.PlaybackInfo info = ctrl.getPlaybackInfo();
            if (info != null) {
                AudioAttributes attrs = info.getAudioAttributes();
                if (attrs != null) {
                    int usage = attrs.getUsage();
                    if (usage == AudioAttributes.USAGE_VOICE_COMMUNICATION
                            || usage == AudioAttributes.USAGE_VOICE_COMMUNICATION_SIGNALLING
                            || usage == AudioAttributes.USAGE_NOTIFICATION_RINGTONE) {
                        return true;
                    }
                }
            }
        } catch (Throwable ignored) {
        }
        return false;
    }

    private static MediaController selectPrimaryMediaController(List<MediaController> controllers) {
        if (controllers == null || controllers.isEmpty()) {
            return null;
        }
        MediaController best = null;
        int bestScore = -1;
        for (MediaController ctrl : controllers) {
            if (isIgnoredMediaController(ctrl)) {
                continue;
            }
            PlaybackState pb = ctrl.getPlaybackState();
            MediaMetadata meta = ctrl.getMetadata();
            int st = pb != null ? pb.getState() : PlaybackState.STATE_NONE;
            boolean hasTitle = meta != null && !firstNonEmpty(
                    meta.getString(MediaMetadata.METADATA_KEY_DISPLAY_TITLE),
                    meta.getString(MediaMetadata.METADATA_KEY_TITLE)
            ).isEmpty();
            long actions = pb != null ? pb.getActions() : 0L;

            int score = 0;
            if (st == PlaybackState.STATE_PLAYING) {
                score = 100;
            } else if (st == PlaybackState.STATE_BUFFERING
                    || st == PlaybackState.STATE_FAST_FORWARDING
                    || st == PlaybackState.STATE_REWINDING) {
                score = 90;
            } else if (st == PlaybackState.STATE_PAUSED) {
                score = 50;
            } else if (st == PlaybackState.STATE_STOPPED && hasTitle) {
                score = 20;
            } else if (hasTitle && actions != 0L) {
                score = 10;
            }
            if (score <= 0) {
                continue;
            }
            if (hasTitle) {
                score += 5;
            }
            if (score > bestScore) {
                bestScore = score;
                best = ctrl;
            }
        }
        return best;
    }

    private static long computeLivePositionMs(PlaybackState pb) {
        if (pb == null) {
            return 0L;
        }
        long pos = pb.getPosition();
        if (pos < 0L) {
            return 0L;
        }
        int st = pb.getState();
        if (st == PlaybackState.STATE_PLAYING || st == PlaybackState.STATE_FAST_FORWARDING || st == PlaybackState.STATE_REWINDING) {
            long lastUpdate = pb.getLastPositionUpdateTime();
            if (lastUpdate > 0L) {
                long delta = SystemClock.elapsedRealtime() - lastUpdate;
                if (delta > 0L) {
                    float speed = pb.getPlaybackSpeed();
                    if (!Float.isFinite(speed) || speed <= 0f) {
                        speed = 1.0f;
                    }
                    pos += (long) (delta * speed);
                }
            }
        }
        return pos < 0L ? 0L : pos;
    }

    private static String playbackStateName(int state) {
        switch (state) {
            case PlaybackState.STATE_PLAYING:
                return "playing";
            case PlaybackState.STATE_PAUSED:
                return "paused";
            case PlaybackState.STATE_BUFFERING:
            case PlaybackState.STATE_CONNECTING:
                return "buffering";
            case PlaybackState.STATE_STOPPED:
                return "stopped";
            case PlaybackState.STATE_FAST_FORWARDING:
            case PlaybackState.STATE_REWINDING:
                return "playing";
            default:
                return "none";
        }
    }

    private static byte[] extractMetadataArtJpeg(Context ctx, MediaMetadata meta) {
        if (meta == null) {
            return null;
        }
        Bitmap bmp = null;
        boolean owned = false;
        try {
            bmp = meta.getBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART);
            if (bmp == null) {
                bmp = meta.getBitmap(MediaMetadata.METADATA_KEY_ART);
            }
            if (bmp == null) {
                bmp = meta.getBitmap(MediaMetadata.METADATA_KEY_DISPLAY_ICON);
            }
            if (bmp == null && ctx != null) {
                String uriStr = firstNonEmpty(
                        meta.getString(MediaMetadata.METADATA_KEY_ALBUM_ART_URI),
                        meta.getString(MediaMetadata.METADATA_KEY_ART_URI),
                        meta.getString(MediaMetadata.METADATA_KEY_DISPLAY_ICON_URI)
                );
                if (uriStr.startsWith("content://") || uriStr.startsWith("file://")) {
                    bmp = decodeLocalUriBitmap(ctx, uriStr);
                    owned = bmp != null;
                }
            }
            if (bmp == null || bmp.isRecycled() || bmp.getWidth() <= 0 || bmp.getHeight() <= 0) {
                return null;
            }
            int w = bmp.getWidth();
            int h = bmp.getHeight();
            Bitmap scaled = bmp;
            boolean scaledOwned = false;
            if (w > MEDIA_ART_MAX_DIM || h > MEDIA_ART_MAX_DIM) {
                float ratio = Math.min((float) MEDIA_ART_MAX_DIM / (float) w, (float) MEDIA_ART_MAX_DIM / (float) h);
                int nw = Math.max(1, Math.round(w * ratio));
                int nh = Math.max(1, Math.round(h * ratio));
                scaled = Bitmap.createScaledBitmap(bmp, nw, nh, true);
                scaledOwned = (scaled != bmp);
            }
            try {
                ByteArrayOutputStream baos = new ByteArrayOutputStream();
                if (!scaled.compress(Bitmap.CompressFormat.JPEG, 88, baos)) {
                    return null;
                }
                return baos.toByteArray();
            } finally {
                if (scaledOwned && scaled != null && !scaled.isRecycled()) {
                    scaled.recycle();
                }
            }
        } catch (Throwable ignored) {
            return null;
        } finally {
            if (owned && bmp != null && !bmp.isRecycled()) {
                bmp.recycle();
            }
        }
    }

    private static Bitmap decodeLocalUriBitmap(Context ctx, String uriStr) {
        InputStream in = null;
        try {
            Uri uri = Uri.parse(uriStr);
            in = ctx.getContentResolver().openInputStream(uri);
            if (in == null) {
                return null;
            }
            BitmapFactory.Options opts = new BitmapFactory.Options();
            opts.inPreferredConfig = Bitmap.Config.ARGB_8888;
            return BitmapFactory.decodeStream(in, null, opts);
        } catch (Throwable ignored) {
            return null;
        } finally {
            if (in != null) {
                try {
                    in.close();
                } catch (Throwable ignored) {
                }
            }
        }
    }

    private static String safeString(String s) {
        return s == null ? "" : s.trim();
    }

    private static String firstNonEmpty(String... vals) {
        if (vals == null) {
            return "";
        }
        for (String v : vals) {
            if (v != null) {
                String t = v.trim();
                if (!t.isEmpty()) {
                    return t;
                }
            }
        }
        return "";
    }

    private static String escapeJson(String s) {
        if (s == null || s.isEmpty()) {
            return "";
        }
        StringBuilder sb = new StringBuilder(s.length() + 8);
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"':
                    sb.append("\\\"");
                    break;
                case '\\':
                    sb.append("\\\\");
                    break;
                case '\b':
                    sb.append("\\b");
                    break;
                case '\f':
                    sb.append("\\f");
                    break;
                case '\n':
                    sb.append("\\n");
                    break;
                case '\r':
                    sb.append("\\r");
                    break;
                case '\t':
                    sb.append("\\t");
                    break;
                default:
                    if (c < 0x20) {
                        sb.append(String.format("\\u%04x", (int) c));
                    } else {
                        sb.append(c);
                    }
                    break;
            }
        }
        return sb.toString();
    }

    private static Drawable loadAppIcon(PackageManager pm, String pkg) throws Exception {
        ResolveInfo ri = null;
        try {
            Intent launch = pm.getLaunchIntentForPackage(pkg);
            if (launch != null) {
                ri = pm.resolveActivity(launch, 0);
                if (ri != null) {
                    Drawable d = ri.loadIcon(pm);
                    if (d != null) {
                        return d;
                    }
                }
            }
        } catch (Throwable ignored) {
        }

        try {
            Drawable d = pm.getApplicationIcon(pkg);
            if (d != null) {
                return d;
            }
        } catch (Throwable ignored) {
        }

        // Direct APK Resources fallback: bypasses OEM theme ContentResolver completely
        ApplicationInfo ai = pm.getApplicationInfo(pkg, 0);
        int iconRes = 0;
        if (ri != null && ri.activityInfo != null && ri.activityInfo.icon != 0) {
            iconRes = ri.activityInfo.icon;
        } else if (ai != null) {
            iconRes = ai.icon;
        }
        if (iconRes == 0) {
            return null;
        }
        Resources appRes = pm.getResourcesForApplication(ai);
        Drawable d = null;
        try {
            d = appRes.getDrawableForDensity(iconRes, DisplayMetrics.DENSITY_XXXHIGH, null);
        } catch (Throwable ignored) {
        }
        if (d == null) {
            d = appRes.getDrawable(iconRes, null);
        }
        return d;
    }

    private static Context createShellContext() throws Exception {
        Class<?> atClass = Class.forName("android.app.ActivityThread");
        Constructor<?> ctor = atClass.getDeclaredConstructor();
        ctor.setAccessible(true);
        Object at = ctor.newInstance();

        Field sCur = atClass.getDeclaredField("sCurrentActivityThread");
        sCur.setAccessible(true);
        sCur.set(null, at);

        Field mSys = atClass.getDeclaredField("mSystemThread");
        mSys.setAccessible(true);
        mSys.setBoolean(at, true);

        if (Build.VERSION.SDK_INT >= 31) {
            try {
                Class<?> ccClass = Class.forName("android.app.ConfigurationController");
                Class<?> atiClass = Class.forName("android.app.ActivityThreadInternal");
                Constructor<?> ccCtor = ccClass.getDeclaredConstructor(atiClass);
                ccCtor.setAccessible(true);
                Object cc = ccCtor.newInstance(at);
                Field ccField = atClass.getDeclaredField("mConfigurationController");
                ccField.setAccessible(true);
                ccField.set(at, cc);
            } catch (Throwable ignored) {
            }
        }

        try {
            Class<?> appBindDataClass = Class.forName("android.app.ActivityThread$AppBindData");
            Constructor<?> abdCtor = appBindDataClass.getDeclaredConstructor();
            abdCtor.setAccessible(true);
            Object appBindData = abdCtor.newInstance();

            ApplicationInfo ai = new ApplicationInfo();
            ai.packageName = SHELL_PKG;

            Field appInfoField = appBindDataClass.getDeclaredField("appInfo");
            appInfoField.setAccessible(true);
            appInfoField.set(appBindData, ai);

            Field mBoundAppField = atClass.getDeclaredField("mBoundApplication");
            mBoundAppField.setAccessible(true);
            mBoundAppField.set(at, appBindData);
        } catch (Throwable ignored) {
        }

        Method getSysCtx = atClass.getDeclaredMethod("getSystemContext");
        getSysCtx.setAccessible(true);
        Context sysCtx = (Context) getSysCtx.invoke(at);

        Context baseCtx = sysCtx;
        try {
            Context pkgCtx = sysCtx.createPackageContext(SHELL_PKG, 0);
            if (pkgCtx != null) {
                baseCtx = pkgCtx;
            }
        } catch (Throwable ignored) {
        }

        Context shellCtx = new ContextWrapper(baseCtx) {
            @Override
            public String getPackageName() {
                return SHELL_PKG;
            }

            @Override
            public String getOpPackageName() {
                return SHELL_PKG;
            }

            @Override
            public AttributionSource getAttributionSource() {
                return new AttributionSource.Builder(SHELL_UID).setPackageName(SHELL_PKG).build();
            }

            @Override
            public Context getApplicationContext() {
                return this;
            }
        };

        try {
            Application app = Instrumentation.newApplication(Application.class, shellCtx);
            Field mInitAppField = atClass.getDeclaredField("mInitialApplication");
            mInitAppField.setAccessible(true);
            mInitAppField.set(at, app);
        } catch (Throwable ignored) {
        }

        return shellCtx;
    }
}
