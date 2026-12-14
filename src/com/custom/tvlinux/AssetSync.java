package com.custom.tvlinux;

import android.content.Context;
import android.content.res.AssetManager;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;

public final class AssetSync {
    private AssetSync() {}

    public static void syncFolder(Context ctx, String assetDir, File outDir) throws IOException {
        if (!outDir.exists() && !outDir.mkdirs()) {
            throw new IOException("Failed to create dir: " + outDir);
        }
        AssetManager am = ctx.getAssets();
        String[] entries = am.list(assetDir);
        if (entries == null) return;
        byte[] buf = new byte[16384];
        for (String name : entries) {
            String childAsset = assetDir + "/" + name;
            File dst = new File(outDir, name);
            String[] sub = am.list(childAsset);
            if (sub != null && sub.length > 0) {
                syncFolder(ctx, childAsset, dst);
            } else {
                try (InputStream in = am.open(childAsset);
                     FileOutputStream out = new FileOutputStream(dst)) {
                    int n;
                    while ((n = in.read(buf)) > 0) {
                        out.write(buf, 0, n);
                    }
                }
            }
        }
    }
}
