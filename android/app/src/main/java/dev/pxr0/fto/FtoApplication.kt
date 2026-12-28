package dev.pxr0.fto
import android.app.Application
import dev.pxr0.fto.data.FtoRepository
class FtoApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        FtoRepository.get(this).ensureStarted()
    }
}