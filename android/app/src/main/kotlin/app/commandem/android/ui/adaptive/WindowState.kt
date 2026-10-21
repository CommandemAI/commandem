package app.commandem.android.ui.adaptive

import android.app.Activity
import androidx.compose.material3.windowsizeclass.ExperimentalMaterial3WindowSizeClassApi
import androidx.compose.material3.windowsizeclass.WindowSizeClass
import androidx.compose.material3.windowsizeclass.calculateWindowSizeClass
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.window.layout.FoldingFeature
import androidx.window.layout.WindowInfoTracker

/**
 * The live [WindowSizeClass] for this [activity] -- compact (a folded
 * cover screen, an ordinary phone) vs medium/expanded (an unfolded inner
 * display, a tablet, landscape). Recomputes on every configuration
 * change (fold/unfold, rotation, multi-window resize): MainActivity
 * declares `android:configChanges` for exactly the configs a fold/unfold
 * triggers, so the Activity -- and this whole composition, including
 * plain `remember` state like a selection or an in-progress draft -- is
 * never torn down and recreated by one, only recomposed.
 */
@OptIn(ExperimentalMaterial3WindowSizeClassApi::class)
@Composable
fun rememberAppWindowSizeClass(activity: Activity): WindowSizeClass = calculateWindowSizeClass(activity)

/**
 * The device's current [FoldPosture], derived from the first
 * [FoldingFeature] reported by [WindowInfoTracker]'s live layout-info
 * flow for [activity]. A device with no hinge (most phones, tablets) or
 * one that's fully open/closed reports [FoldPosture.FLAT] -- see
 * [foldPostureFor] for the pure classification this wraps and unit
 * tests directly.
 */
@Composable
fun rememberFoldPosture(activity: Activity): FoldPosture {
    val windowInfoTracker = remember(activity) { WindowInfoTracker.getOrCreate(activity) }
    val layoutInfoFlow = remember(activity) { windowInfoTracker.windowLayoutInfo(activity) }
    val layoutInfo by layoutInfoFlow.collectAsState(initial = null)
    val hinge = layoutInfo?.displayFeatures?.filterIsInstance<FoldingFeature>()?.firstOrNull()
    val orientation = hinge?.orientation?.let {
        if (it == FoldingFeature.Orientation.VERTICAL) HingeOrientation.VERTICAL else HingeOrientation.HORIZONTAL
    }
    return foldPostureFor(isSeparating = hinge?.isSeparating ?: false, orientation = orientation)
}
