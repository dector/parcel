/*
 * Copyright 2026 The Android Open Source Project
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package space.dector.parcel.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp

private val ParcelDark = darkColorScheme(
  primary = Color(0xFFFDBA74), onPrimary = Color(0xFF3D1E00),
  primaryContainer = Color(0xFF52341D), onPrimaryContainer = Color(0xFFFFDBBB),
  secondary = Color(0xFFE0C4AE), onSecondary = Color(0xFF39291E),
  secondaryContainer = Color(0xFF43362B), onSecondaryContainer = Color(0xFFF5DAC4),
  tertiary = Color(0xFFA8D6AB), onTertiary = Color(0xFF19371E),
  tertiaryContainer = Color(0xFF29402B), onTertiaryContainer = Color(0xFFCBEBCC),
  background = Color(0xFF1F1D1A), onBackground = Color(0xFFF4EFEA),
  surface = Color(0xFF1F1D1A), onSurface = Color(0xFFF4EFEA), onSurfaceVariant = Color(0xFFCFC6BC),
  surfaceContainerLowest = Color(0xFF181614), surfaceContainerLow = Color(0xFF272420),
  surfaceContainer = Color(0xFF302C27), surfaceContainerHigh = Color(0xFF3A352F),
  surfaceContainerHighest = Color(0xFF443C34),
  outline = Color(0xFF9A8B7E), outlineVariant = Color(0xFF4F453B),
  error = Color(0xFFFFB4AB), onError = Color(0xFF690005),
  errorContainer = Color(0xFF562524), onErrorContainer = Color(0xFFFFDAD6),
)

private val ParcelLight = lightColorScheme(
  primary = Color(0xFF884012), onPrimary = Color.White,
  primaryContainer = Color(0xFFFFDDBF), onPrimaryContainer = Color(0xFF3E1D08),
  secondary = Color(0xFF745740), onSecondary = Color.White,
  secondaryContainer = Color(0xFFF3E2D3), onSecondaryContainer = Color(0xFF352519),
  tertiary = Color(0xFF31633A), onTertiary = Color.White,
  tertiaryContainer = Color(0xFFD8ECD9), onTertiaryContainer = Color(0xFF193B22),
  background = Color(0xFFFFF8F1), onBackground = Color(0xFF2D2119),
  surface = Color(0xFFFFF8F1), onSurface = Color(0xFF2D2119), onSurfaceVariant = Color(0xFF655345),
  surfaceContainerLowest = Color(0xFFFFFDFA), surfaceContainerLow = Color(0xFFFBF0E6),
  surfaceContainer = Color(0xFFF5E8DC), surfaceContainerHigh = Color(0xFFEDDFD1),
  surfaceContainerHighest = Color(0xFFE7D8CB),
  outline = Color(0xFF897365), outlineVariant = Color(0xFFDAC8B7),
  error = Color(0xFF9B302A), onError = Color.White,
  errorContainer = Color(0xFFFDE4DF), onErrorContainer = Color(0xFF661712),
)

private val ParcelShapes = Shapes(
  small = RoundedCornerShape(8.dp),
  medium = RoundedCornerShape(12.dp),
  large = RoundedCornerShape(18.dp),
  extraLarge = RoundedCornerShape(24.dp),
)

@Composable
fun ParcelTheme(
  darkTheme: Boolean = isSystemInDarkTheme(),
  content: @Composable () -> Unit,
) {
  MaterialTheme(
    colorScheme = if (darkTheme) ParcelDark else ParcelLight,
    typography = ParcelTypography,
    shapes = ParcelShapes,
    content = content,
  )
}
