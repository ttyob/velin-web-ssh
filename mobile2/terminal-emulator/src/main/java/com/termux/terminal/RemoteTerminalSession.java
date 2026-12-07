package com.termux.terminal;

import java.nio.charset.StandardCharsets;

/**
 * A terminal session whose transport is remote (an SSH session proxied by the
 * Jeex server over a WebSocket) instead of a local pseudo terminal. The
 * emulator, screen buffer and scrollback are the upstream Termux ones; only the
 * byte transport and the resize notification are swapped out.
 */
public final class RemoteTerminalSession extends TerminalOutput {

    /** Transport callbacks owned by the app. */
    public interface Client {
        void onWrite(byte[] data);

        void onResize(int columns, int rows);

        void onTitleChanged(String title);

        void onBell();

        void onCopyTextToClipboard(String text);

        void onPasteTextFromClipboard();

        void onColorsChanged();

        void onScreenUpdate();
    }

    public String mSessionName = "";

    private final Client mClient;
    private final TerminalEmulator mEmulator;

    /**
     * Terminal-generated replies (device attributes, cursor reports and the
     * like) must not be written back while replaying history: the queries in
     * the replay were answered when they originally arrived, and answering
     * them again would inject garbage into the live shell.
     */
    private boolean suppressWrites;

    public RemoteTerminalSession(int columns, int rows, int transcriptRows, Client client,
                                 TerminalSessionClient sessionClient) {
        mClient = client;
        mEmulator = new TerminalEmulator(this, Math.max(2, columns), Math.max(2, rows),
            transcriptRows, sessionClient);
    }

    public TerminalEmulator getEmulator() {
        return mEmulator;
    }

    public void updateSize(int columns, int rows) {
        if (columns < 2 || rows < 2) return;
        mEmulator.resize(columns, rows);
        mClient.onResize(columns, rows);
    }

    /** Feed raw bytes received from the server into the emulator. */
    public void append(byte[] data, int count) {
        mEmulator.append(data, count);
        mClient.onScreenUpdate();
    }

    /** Resize for replay without notifying the remote side yet. */
    public void resizeForReplay(int columns, int rows) {
        if (columns < 2 || rows < 2) return;
        if (columns == mEmulator.mColumns && rows == mEmulator.mRows) return;
        mEmulator.resize(columns, rows);
    }

    /** Feed replayed history without answering terminal queries in it. */
    public void appendReplay(byte[] data, int count) {
        suppressWrites = true;
        try {
            mEmulator.append(data, count);
        } finally {
            suppressWrites = false;
        }
        mClient.onScreenUpdate();
    }

    @Override
    public void write(byte[] data, int offset, int count) {
        if (suppressWrites || count <= 0) return;
        byte[] copy = new byte[count];
        System.arraycopy(data, offset, copy, 0, count);
        mClient.onWrite(copy);
    }

    public void writeCodePoint(boolean prependEscape, int codePoint) {
        if (codePoint > 0x10FFFF || (codePoint >= 0xD800 && codePoint <= 0xDFFF)) {
            // Not a valid Unicode code point.
            return;
        }
        StringBuilder builder = new StringBuilder(3);
        if (prependEscape) builder.append('\u001b');
        builder.appendCodePoint(codePoint);
        mClient.onWrite(builder.toString().getBytes(StandardCharsets.UTF_8));
    }

    /**
     * Paste text using the emulator's current bracketed-paste mode. This
     * sanitizes control characters and wraps the payload when the remote
     * program enabled bracketed paste, which TUIs such as Codex rely on to
     * recognize an explicit paste instead of a burst of keystrokes.
     */
    public void paste(String text) {
        if (text == null || text.isEmpty()) return;
        mEmulator.paste(text);
    }

    @Override
    public void titleChanged(String oldTitle, String newTitle) {
        mClient.onTitleChanged(newTitle == null ? "" : newTitle);
    }

    @Override
    public void onCopyTextToClipboard(String text) {
        mClient.onCopyTextToClipboard(text);
    }

    @Override
    public void onPasteTextFromClipboard() {
        mClient.onPasteTextFromClipboard();
    }

    @Override
    public void onBell() {
        mClient.onBell();
    }

    @Override
    public void onColorsChanged() {
        mClient.onColorsChanged();
    }
}

