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
import android.graphics.Canvas;
import android.graphics.drawable.Drawable;
import android.os.Binder;
import android.os.Build;
import android.os.Bundle;
import android.os.IBinder;
import android.os.Looper;
import android.os.Parcel;
import android.os.PowerManager;
import android.os.RemoteException;
import android.service.notification.StatusBarNotification;
import android.system.Os;
import android.util.Base64;
import android.util.DisplayMetrics;

import java.io.ByteArrayOutputStream;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.lang.reflect.InvocationHandler;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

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
