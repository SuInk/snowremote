package com.anyremote.app.stream

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/// 画中画 (PictureInPicture).
class PictureInPictureTest {
    @Test fun theSmallWindowHasThePicturesShape() {
        assertEquals(1920 to 1200, PictureInPicture.aspect(1920, 1200))
        assertEquals(900 to 2000, PictureInPicture.aspect(900, 2000))
    }

    @Test fun oneTooLongForAndroidIsHeldWithinWhatItAllows() {
        assertEquals(239 to 100, PictureInPicture.aspect(5120, 1440))
        assertEquals(100 to 239, PictureInPicture.aspect(1000, 2500))
    }

    @Test fun noneBeforeThePicture() {
        assertNull(PictureInPicture.aspect(0, 0))
    }

    @Test fun pipModeRoundTripAndFallback() {
        assertEquals(PipMode.OFF, PipMode.of(null))
        assertEquals(PipMode.OFF, PipMode.of("unknown"))
        assertEquals(PipMode.AUTOMATIC, PipMode.of("automatic"))
        assertEquals(PipMode.MANUAL, PipMode.of("manual"))
        assertEquals(PipMode.OFF, PipMode.of("off"))
    }
}
