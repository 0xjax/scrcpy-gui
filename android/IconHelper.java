import android.app.Application;
import android.app.Instrumentation;
import android.content.AttributionSource;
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
import android.os.Build;
import android.os.Looper;
import android.util.Base64;
import android.util.DisplayMetrics;

import java.io.ByteArrayOutputStream;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.lang.reflect.Method;

public final class IconHelper {
    private static final int ICON_SIZE = 192;
    private static final int SHELL_UID = 2000;
    private static final String SHELL_PKG = "com.android.shell";

    public static void main(String[] args) {
        if (args == null || args.length == 0) {
            System.exit(0);
            return;
        }
        try {
            Looper.prepareMainLooper();
            Context ctx = createShellContext();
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
