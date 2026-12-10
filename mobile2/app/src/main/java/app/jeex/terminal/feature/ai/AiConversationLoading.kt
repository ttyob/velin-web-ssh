package app.jeex.terminal.feature.ai

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

/** A stable conversation-shaped placeholder; no repeated full-screen spinner. */
@Composable
internal fun ConversationSkeleton(modifier: Modifier = Modifier) {
    Column(modifier.padding(horizontal = 14.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Spacer(Modifier.weight(1f))
        Surface(modifier = Modifier.fillMaxWidth(.58f).height(44.dp).align(Alignment.End),
            color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = .35f), shape = RoundedCornerShape(14.dp)) {}
        Surface(modifier = Modifier.fillMaxWidth(.92f).height(110.dp),
            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = .38f), shape = RoundedCornerShape(14.dp)) {}
        Surface(modifier = Modifier.fillMaxWidth(.45f).height(40.dp).align(Alignment.End),
            color = MaterialTheme.colorScheme.primaryContainer.copy(alpha = .35f), shape = RoundedCornerShape(14.dp)) {}
        Surface(modifier = Modifier.fillMaxWidth(.92f).height(92.dp),
            color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = .38f), shape = RoundedCornerShape(14.dp)) {}
    }
}
