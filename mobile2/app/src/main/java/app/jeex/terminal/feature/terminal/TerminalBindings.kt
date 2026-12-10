package app.jeex.terminal.feature.terminal

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.util.Log
import android.view.KeyEvent
import android.view.MotionEvent
import com.termux.terminal.RemoteTerminalSession
import com.termux.terminal.TerminalSession
import com.termux.terminal.TerminalSessionClient
import com.termux.view.TerminalView
import com.termux.view.TerminalViewClient

/**
 * Glue between the Termux renderer and the socket transport. One instance is
 * shared by [RemoteTerminalSession] and [TerminalView] so both halves of the
 * emulator talk to the same callbacks.
 */
class TerminalBindings(private val context: Context) :
    RemoteTerminalSession.Client,
    TerminalSessionClient,
    TerminalViewClient {

    var session: RemoteTerminalSession? = null
    var view: TerminalView? = null

    var sendBytes: (ByteArray) -> Unit = {}
    var resizeTerminal: (cols: Int, rows: Int) -> Unit = { _, _ -> }
    var zoomTerminal: (Float) -> Unit = {}
    var onTapped: () -> Unit = {}
    var onTapLink: ((MotionEvent) -> Boolean)? = null
    var onScaleCommitted: () -> Unit = {}
    var onScreenUpdate: () -> Unit = {}
    var onCopyModeChanged: (Boolean) -> Unit = {}
    var readCtrlDown: () -> Boolean = { false }
    var onCtrlConsumed: () -> Unit = {}

    private val clipboard: ClipboardManager?
        get() = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager

    private fun copyToClipboard(text: String?) {
        val value = text ?: return
        if (value.isEmpty()) return
        clipboard?.setPrimaryClip(ClipData.newPlainText("terminal", value))
    }

    fun pasteClipboard() {
        val item = clipboard?.primaryClip ?: return
        if (item.itemCount <= 0) return
        val text = item.getItemAt(0).coerceToText(context)?.toString() ?: return
        if (text.isEmpty()) return
        val term = session
        if (term != null) {
            term.paste(text)
        } else {
            sendBytes(text.toByteArray(Charsets.UTF_8))
        }
    }

    // ---- RemoteTerminalSession.Client ----

    override fun onWrite(data: ByteArray) {
        sendBytes(data)
    }

    override fun onResize(columns: Int, rows: Int) {
        resizeTerminal(columns, rows)
    }

    override fun onTitleChanged(title: String) {}

    override fun onBell() {}

    override fun onCopyTextToClipboard(text: String) {
        copyToClipboard(text)
    }

    override fun onPasteTextFromClipboard() {
        pasteClipboard()
    }

    override fun onColorsChanged() {}

    override fun onScreenUpdate() {
        onScreenUpdate.invoke()
    }

    // ---- TerminalSessionClient ----

    override fun onTextChanged(changedSession: TerminalSession?) {
        onScreenUpdate.invoke()
    }

    override fun onTitleChanged(changedSession: TerminalSession?) {}

    override fun onSessionFinished(finishedSession: TerminalSession?) {}

    override fun onCopyTextToClipboard(session: TerminalSession?, text: String?) {
        copyToClipboard(text)
    }

    override fun onPasteTextFromClipboard(session: TerminalSession?) {
        pasteClipboard()
    }

    override fun onBell(session: TerminalSession?) {}

    override fun onColorsChanged(session: TerminalSession?) {}

    override fun onTerminalCursorStateChange(state: Boolean) {}

    override fun getTerminalCursorStyle(): Int? = null

    // ---- TerminalViewClient ----

    override fun onScale(scale: Float): Float {
        zoomTerminal(scale)
        // Returning 1 keeps the view's accumulator neutral so every callback
        // delivers an incremental factor instead of a growing total.
        return 1f
    }

    override fun onScaleEnd() {
        onScaleCommitted()
    }

    override fun onSingleTapUp(e: MotionEvent?) {
        if (e != null && onTapLink?.invoke(e) == true) return
        onTapped()
    }

    override fun shouldBackButtonBeMappedToEscape(): Boolean = false

    override fun shouldEnforceCharBasedInput(): Boolean = true

    override fun shouldUseCtrlSpaceWorkaround(): Boolean = false

    override fun isTerminalViewSelected(): Boolean = true

    override fun copyModeChanged(copyMode: Boolean) {
        onCopyModeChanged(copyMode)
    }

    override fun onKeyDown(keyCode: Int, e: KeyEvent?, session: RemoteTerminalSession?): Boolean {
        // Preserve Ctrl+C as the terminal interrupt; desktop-style copy/paste
        // uses Ctrl+Shift so external keyboards do not send accidental commands.
        if (e == null || !e.isCtrlPressed || !e.isShiftPressed || e.isAltPressed || e.isMetaPressed) return false
        return when (keyCode) {
            KeyEvent.KEYCODE_C -> {
                if (e.repeatCount == 0) copyToClipboard(view?.selectedText)
                true
            }
            KeyEvent.KEYCODE_V -> {
                if (e.repeatCount == 0) pasteClipboard()
                true
            }
            else -> false
        }
    }

    override fun onKeyUp(keyCode: Int, e: KeyEvent?): Boolean = false

    override fun onLongPress(event: MotionEvent?): Boolean = false

    override fun readControlKey(): Boolean {
        val active = readCtrlDown()
        if (active) onCtrlConsumed()
        return active
    }

    override fun readAltKey(): Boolean = false

    override fun readShiftKey(): Boolean = false

    override fun readFnKey(): Boolean = false

    override fun onCodePoint(codePoint: Int, ctrlDown: Boolean, session: RemoteTerminalSession?): Boolean = false

    override fun onEmulatorSet() {
        onScreenUpdate.invoke()
    }

    override fun logError(tag: String?, message: String?) {
        Log.e(tag ?: "Terminal", message ?: "")
    }

    override fun logWarn(tag: String?, message: String?) {
        Log.w(tag ?: "Terminal", message ?: "")
    }

    override fun logInfo(tag: String?, message: String?) {
        Log.i(tag ?: "Terminal", message ?: "")
    }

    override fun logDebug(tag: String?, message: String?) {}

    override fun logVerbose(tag: String?, message: String?) {}

    override fun logStackTraceWithMessage(tag: String?, message: String?, e: Exception?) {}

    override fun logStackTrace(tag: String?, e: Exception?) {}
}
