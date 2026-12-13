package space.dector.parcel

import androidx.compose.runtime.Composable
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation3.runtime.entryProvider
import androidx.navigation3.runtime.rememberNavBackStack
import androidx.navigation3.ui.NavDisplay
import space.dector.parcel.ui.main.MainScreen
import space.dector.parcel.ui.main.MainScreenViewModel

@Composable
fun MainNavigation() {
  val backStack = rememberNavBackStack(Main)
  val parcelViewModel: MainScreenViewModel = viewModel()

  NavDisplay(
    backStack = backStack,
    onBack = { backStack.removeLastOrNull() },
    entryProvider =
      entryProvider {
        entry<Main> {
          MainScreen(viewModel = parcelViewModel)
        }
      },
  )
}
