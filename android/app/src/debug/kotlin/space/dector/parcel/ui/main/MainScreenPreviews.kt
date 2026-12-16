package space.dector.parcel.ui.main

import android.content.res.Configuration
import androidx.compose.runtime.Composable
import androidx.compose.ui.tooling.preview.Preview
import space.dector.parcel.data.BuildDetails
import space.dector.parcel.data.CatalogApp
import space.dector.parcel.data.CatalogBuild
import space.dector.parcel.ui.theme.ParcelTheme

@Preview(name = "Light", widthDp = 393, heightDp = 852, uiMode = Configuration.UI_MODE_NIGHT_NO)
@Preview(name = "Dark", widthDp = 393, heightDp = 852, uiMode = Configuration.UI_MODE_NIGHT_YES)
private annotation class ParcelPhonePreviews

private val sampleApp = CatalogApp(name = "Field Notes", path = "/apps/field-notes")
private val sampleBuild = CatalogBuild(
  filename = "field-notes-2.4.0.apk",
  versionName = "2.4.0",
  versionCode = 20400,
  uploadedAt = "2026-01-15T14:30:00Z",
  path = "${sampleApp.path}/builds/20400",
  downloadAvailable = true,
)
private val catalogState = MainScreenUiState(
  signedIn = true,
  apps = listOf(sampleApp, CatalogApp(name = "Trail Maps", path = "/apps/trail-maps")),
)

@ParcelPhonePreviews
@Composable
private fun SignInPreview() {
  ParcelTheme { MainScreenContent(state = MainScreenUiState()) }
}

@ParcelPhonePreviews
@Composable
private fun AppCatalogPreview() {
  ParcelTheme { MainScreenContent(state = catalogState) }
}

@ParcelPhonePreviews
@Composable
private fun BuildHistoryPreview() {
  val state = catalogState.copy(
    app = sampleApp,
    builds = listOf(
      sampleBuild,
      sampleBuild.copy(
        filename = "field-notes-2.3.0.apk",
        versionName = "2.3.0",
        versionCode = 20300,
        uploadedAt = "2026-01-08T14:30:00Z",
        path = "${sampleApp.path}/builds/20300",
      ),
    ),
    nextCursor = "20300",
  )
  ParcelTheme { MainScreenContent(state = state) }
}

@ParcelPhonePreviews
@Composable
private fun ApkDetailsPreview() {
  val state = catalogState.copy(
    app = sampleApp,
    build = sampleBuild,
    details = BuildDetails(
      build = sampleBuild,
      packageId = "com.example.fieldnotes",
      downloadPath = "${sampleBuild.path}/download",
    ),
    newerThanInstalled = true,
  )
  ParcelTheme { MainScreenContent(state = state) }
}
