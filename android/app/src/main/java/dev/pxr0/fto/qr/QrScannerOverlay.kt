package dev.pxr0.fto.qr

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

@Composable
fun QrScannerOverlay(
    title: String,
    subtitle: String,
    onResult: (ByteArray) -> Unit,
    onDismiss: () -> Unit
) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val haptic = LocalHapticFeedback.current
    var hasPermission by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
        )
    }
    BackHandler(onBack = onDismiss)

    var torchOn by remember { mutableStateOf(false) }
    var boundCamera by remember { mutableStateOf<Camera?>(null) }
    var zoomRatio by remember { mutableFloatStateOf(1f) }
    var maxZoom by remember { mutableFloatStateOf(4f) }

    fun applyZoom(target: Float) {
        val cam = boundCamera ?: return
        val state = cam.cameraInfo.zoomState.value
        val minZ = state?.minZoomRatio ?: 1f
        val maxZ = state?.maxZoomRatio ?: maxZoom
        val clamped = target.coerceIn(minZ, maxZ)
        zoomRatio = clamped
        cam.cameraControl.setZoomRatio(clamped)
    }
    val delivered = remember { AtomicBoolean(false) }
    val analysisExecutor = remember { Executors.newSingleThreadExecutor() }

    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        hasPermission = granted
    }

    LaunchedEffect(Unit) {
        if (!hasPermission) {
            launcher.launch(Manifest.permission.CAMERA)
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            analysisExecutor.shutdown()
        }
    }

    val infinite = rememberInfiniteTransition(label = "scanLine")
    val scanProgress by infinite.animateFloat(
        initialValue = 0.08f,
        targetValue = 0.92f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 1900, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse
        ),
        label = "scanY"
    )

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(FtoColors.Bg)
            .pointerInput(boundCamera) {
                detectTransformGestures { _, _, zoom, _ ->
                    if (zoom != 1f) {
                        applyZoom(zoomRatio * zoom)
                    }
                }
            }
    ) {
        if (hasPermission) {
            AndroidView(
                modifier = Modifier.fillMaxSize(),
                factory = { ctx ->
                    val previewView = PreviewView(ctx).apply {
                        scaleType = PreviewView.ScaleType.FILL_CENTER
                    }
                    val providerFuture = ProcessCameraProvider.getInstance(ctx)
                    providerFuture.addListener(
                        {
                            val provider = providerFuture.get()
                            val preview = Preview.Builder().build().also {
                                it.surfaceProvider = previewView.surfaceProvider
                            }
                            val resolution = ResolutionSelector.Builder()
                                .setResolutionStrategy(ResolutionStrategy.HIGHEST_AVAILABLE_STRATEGY)
                                .build()
                            val analysis = ImageAnalysis.Builder()
                                .setResolutionSelector(resolution)
                                .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                                .build()
                            analysis.setAnalyzer(analysisExecutor) { proxy ->
                                try {
                                    if (!delivered.get()) {
                                        val bytes = QrCodec.decodeFromImageProxy(proxy)
                                        if (bytes != null && bytes.isNotEmpty() && delivered.compareAndSet(false, true)) {
                                            previewView.post {
                                                haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                                onResult(bytes)
                                            }
                                        }
                                    }
                                } finally {
                                    proxy.close()
                                }
                            }
                            runCatching {
                                provider.unbindAll()
                                val cam = provider.bindToLifecycle(
                                    lifecycleOwner,
                                    CameraSelector.DEFAULT_BACK_CAMERA,
                                    preview,
                                    analysis
                                )
                                boundCamera = cam
                                cam.cameraInfo.zoomState.value?.let { zs ->
                                    maxZoom = zs.maxZoomRatio
                                    zoomRatio = zs.zoomRatio
                                }
                            }
                        },
                        ContextCompat.getMainExecutor(ctx)
                    )
                    previewView
                }
            )

            Canvas(
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer(compositingStrategy = CompositingStrategy.Offscreen)
            ) {
                val boxSize = minOf(size.width * 0.68f, 268.dp.toPx())
                val left = (size.width - boxSize) / 2f
                val top = (size.height - boxSize) / 2f - 28.dp.toPx()
                val corner = 24.dp.toPx()
                val strokeW = 3.dp.toPx()
                val arm = 30.dp.toPx()

                drawRect(color = Color(0xB8050507))
                drawRoundRect(
                    color = Color.Transparent,
                    topLeft = Offset(left, top),
                    size = Size(boxSize, boxSize),
                    cornerRadius = CornerRadius(corner, corner),
                    blendMode = BlendMode.Clear
                )
                drawRoundRect(
                    color = Color.White.copy(alpha = 0.14f),
                    topLeft = Offset(left, top),
                    size = Size(boxSize, boxSize),
                    cornerRadius = CornerRadius(corner, corner),
                    style = Stroke(width = 1.dp.toPx())
                )

                val scanY = top + boxSize * scanProgress
                drawLine(
                    brush = Brush.horizontalGradient(
                        colors = listOf(Color.Transparent, FtoColors.Accent.copy(alpha = 0.85f), Color.Transparent),
                        startX = left + 18.dp.toPx(),
                        endX = left + boxSize - 18.dp.toPx()
                    ),
                    start = Offset(left + 18.dp.toPx(), scanY),
                    end = Offset(left + boxSize - 18.dp.toPx(), scanY),
                    strokeWidth = 2.dp.toPx(),
                    cap = StrokeCap.Round
                )

                val accent = FtoColors.Accent
                val bracketStyle = Stroke(width = strokeW, cap = StrokeCap.Round, join = StrokeJoin.Round)
                val paths = listOf(
                    Path().apply {
                        moveTo(left, top + arm)
                        lineTo(left, top + corner)
                        quadraticTo(left, top, left + corner, top)
                        lineTo(left + arm, top)
                    },
                    Path().apply {
                        moveTo(left + boxSize - arm, top)
                        lineTo(left + boxSize - corner, top)
                        quadraticTo(left + boxSize, top, left + boxSize, top + corner)
                        lineTo(left + boxSize, top + arm)
                    },
                    Path().apply {
                        moveTo(left, top + boxSize - arm)
                        lineTo(left, top + boxSize - corner)
                        quadraticTo(left, top + boxSize, left + corner, top + boxSize)
                        lineTo(left + arm, top + boxSize)
                    },
                    Path().apply {
                        moveTo(left + boxSize - arm, top + boxSize)
                        lineTo(left + boxSize - corner, top + boxSize)
                        quadraticTo(left + boxSize, top + boxSize, left + boxSize, top + boxSize - corner)
                        lineTo(left + boxSize, top + boxSize - arm)
                    }
                )
                paths.forEach { drawPath(it, color = accent, style = bracketStyle) }
            }
        } else {
            Column(
                modifier = Modifier
                    .align(Alignment.Center)
                    .padding(horizontal = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally
            ) {
                Icon(
                    imageVector = FtoIcons.Scan,
                    contentDescription = null,
                    tint = FtoColors.Muted,
                    modifier = Modifier.size(40.dp)
                )
                Spacer(modifier = Modifier.height(16.dp))
                Text(
                    text = "Camera access required",
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.Bold,
                    fontSize = 22.sp,
                    color = FtoColors.Ink
                )
                Spacer(modifier = Modifier.height(24.dp))
                FtoPrimaryButton(
                    text = "Allow camera",
                    onClick = { launcher.launch(Manifest.permission.CAMERA) },
                    modifier = Modifier.fillMaxWidth()
                )
            }
        }

        Column(
            modifier = Modifier
                .align(Alignment.TopCenter)
                .fillMaxWidth()
                .background(
                    Brush.verticalGradient(
                        listOf(Color(0xB8050507), Color.Transparent)
                    )
                )
                .statusBarsPadding()
                .padding(horizontal = 20.dp, vertical = 16.dp),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Text(
                text = title,
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 18.sp,
                color = FtoColors.Ink
            )
            if (subtitle.isNotBlank()) {
                Spacer(modifier = Modifier.height(4.dp))
                Text(
                    text = subtitle,
                    fontFamily = FontSatoshi,
                    fontSize = 13.sp,
                    color = FtoColors.Muted
                )
            }
        }

        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .background(
                    Brush.verticalGradient(
                        listOf(Color.Transparent, Color(0xCC050507), Color(0xF5050507))
                    )
                )
                .navigationBarsPadding()
                .padding(horizontal = 24.dp, vertical = 24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            if (hasPermission && maxZoom > 1.2f) {
                val presets = listOf(1f, 2f, 3f).filter { it <= maxZoom + 0.05f }
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color(0xB8111318))
                        .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(999.dp))
                        .padding(4.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    presets.forEach { z ->
                        val active = kotlin.math.abs(zoomRatio - z) < 0.35f
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (active) FtoColors.Accent else Color.Transparent)
                                .clickable { applyZoom(z) }
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = "${z.toInt()}x",
                                fontFamily = FontMono,
                                fontWeight = FontWeight.Bold,
                                fontSize = 12.sp,
                                letterSpacing = MonoTracking,
                                color = if (active) FtoColors.AccentInk else FtoColors.Ink
                            )
                        }
                    }
                }
            }
            Row(
                horizontalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically
            ) {
            if (hasPermission && boundCamera?.cameraInfo?.hasFlashUnit() == true) {
                Box(
                    modifier = Modifier
                        .size(56.dp)
                        .clip(CircleShape)
                        .background(if (torchOn) FtoColors.Accent else Color(0xCC111318))
                        .border(
                            1.dp,
                            if (torchOn) FtoColors.Accent else FtoColors.LineStrong,
                            CircleShape
                        )
                        .clickable {
                            torchOn = !torchOn
                            boundCamera?.cameraControl?.enableTorch(torchOn)
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = if (torchOn) FtoIcons.FlashOn else FtoIcons.FlashOff,
                        contentDescription = "Toggle flash",
                        tint = if (torchOn) FtoColors.AccentInk else FtoColors.Ink,
                        modifier = Modifier.size(22.dp)
                    )
                }
            }

            Row(
                modifier = Modifier
                    .height(56.dp)
                    .clip(RoundedCornerShape(28.dp))
                    .background(Color(0xCC111318))
                    .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(28.dp))
                    .clickable(onClick = onDismiss)
                    .padding(horizontal = 28.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Icon(
                    imageVector = FtoIcons.Close,
                    contentDescription = null,
                    tint = FtoColors.Ink,
                    modifier = Modifier.size(18.dp)
                )
                Text(
                    text = "Cancel",
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.Bold,
                    fontSize = 15.sp,
                    color = FtoColors.Ink
                )
            }
            }
        }
    }
}
