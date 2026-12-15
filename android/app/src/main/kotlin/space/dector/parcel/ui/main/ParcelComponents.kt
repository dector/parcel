package space.dector.parcel.ui.main

import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalLocale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import java.text.DateFormat
import java.text.SimpleDateFormat
import java.util.Locale
import space.dector.parcel.R

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ParcelAppBar(
  parent: String?,
  onBack: () -> Unit,
  backEnabled: Boolean,
  showCatalogActions: Boolean,
  actionsEnabled: Boolean,
  onRefresh: () -> Unit,
  onSignOut: () -> Unit,
) {
  var expanded by remember { mutableStateOf(false) }
  TopAppBar(
    colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.surfaceContainerLow),
    navigationIcon = {
      if (parent != null) {
        IconButton(onClick = onBack, enabled = backEnabled) {
          Icon(painterResource(R.drawable.parcel_back), contentDescription = "Back to $parent")
        }
      }
    },
    title = {
      Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        ParcelMark(size = 32, accent = true)
        Text(stringResource(R.string.app_name), style = MaterialTheme.typography.titleLarge)
      }
    },
    actions = {
      if (showCatalogActions) {
        Box {
          IconButton(onClick = { expanded = true }, enabled = actionsEnabled) {
            Icon(painterResource(R.drawable.parcel_more), contentDescription = "Catalog actions")
          }
          DropdownMenu(expanded = expanded, onDismissRequest = { expanded = false }) {
            DropdownMenuItem(text = { Text("Refresh catalog") }, onClick = { expanded = false; onRefresh() })
            DropdownMenuItem(text = { Text("Sign out") }, onClick = { expanded = false; onSignOut() })
          }
        }
      }
    },
  )
}

@Composable
internal fun ParcelMark(size: Int = 44, accent: Boolean = false) {
  val colors = MaterialTheme.colorScheme
  Surface(
    modifier = Modifier.size(size.dp),
    shape = MaterialTheme.shapes.medium,
    color = if (accent) colors.primary else colors.primaryContainer,
    contentColor = if (accent) colors.onPrimary else colors.onPrimaryContainer,
  ) {
    Box(contentAlignment = Alignment.Center) {
      Icon(painterResource(R.drawable.parcel_box), null, modifier = Modifier.size((size * 0.56f).dp))
    }
  }
}

@Composable
internal fun ScreenHeading(kicker: String, title: String, subtitle: String? = null, mark: Boolean = false) {
  Column(Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
    if (mark) ParcelMark(size = 56, accent = true)
    Text(kicker, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
    Text(title, modifier = Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineLarge)
    if (subtitle != null) {
      Text(subtitle, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
  }
}

@Composable
internal fun CatalogRow(title: String, subtitle: String?, onClick: () -> Unit, enabled: Boolean) {
  val colors = MaterialTheme.colorScheme
  Surface(
    onClick = onClick, enabled = enabled, modifier = Modifier.fillMaxWidth(),
    shape = MaterialTheme.shapes.large,
    color = colors.surfaceContainerLow,
    border = BorderStroke(1.dp, colors.outlineVariant),
  ) {
    Row(
      modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
      verticalAlignment = Alignment.CenterVertically,
      horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
      ParcelMark()
      Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        if (subtitle != null) Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
      }
      Icon(painterResource(R.drawable.parcel_chevron), null, tint = colors.onSurfaceVariant)
    }
  }
}

@Composable
internal fun ParcelPanel(content: @Composable () -> Unit) {
  Surface(
    modifier = Modifier.fillMaxWidth(),
    shape = MaterialTheme.shapes.large,
    color = MaterialTheme.colorScheme.surfaceContainerLow,
    border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
    content = content,
  )
}

@Composable
internal fun EmptyPanel(title: String, message: String) {
  ParcelPanel {
    Column(Modifier.padding(18.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
      Text(title, style = MaterialTheme.typography.titleMedium)
      Text(message, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
  }
}

@Composable
internal fun ActionLabel(@DrawableRes icon: Int, label: String) {
  Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    Icon(painterResource(icon), null, modifier = Modifier.size(18.dp))
    Text(label)
  }
}

@Composable
internal fun uploadedDate(timestamp: String, includeTime: Boolean = false): String {
  val locale = LocalLocale.current.platformLocale
  return remember(timestamp, locale, includeTime) {
    val date = sequenceOf("yyyy-MM-dd'T'HH:mm:ssXXX", "yyyy-MM-dd'T'HH:mm:ss.SSSXXX")
      .firstNotNullOfOrNull { pattern ->
        runCatching { SimpleDateFormat(pattern, Locale.ROOT).apply { isLenient = false }.parse(timestamp) }
          .getOrNull()
      }
    if (date == null) timestamp else if (includeTime) {
      DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT, locale).format(date)
    } else {
      DateFormat.getDateInstance(DateFormat.MEDIUM, locale).format(date)
    }
  }
}
