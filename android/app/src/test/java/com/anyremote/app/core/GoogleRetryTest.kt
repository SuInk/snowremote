package com.anyremote.app.core

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class GoogleRetryTest {
    private val providers = SignInProviders(google = true, googleClients = SignInProviders.GoogleClients("web", "desktop"))

    @Test fun unrelatedErrorsNeverOfferGoogle() {
        val failure = AccountFailure("Network error")
        assertFalse(failure.offersBrowser(false, providers))
        assertFalse(failure.offersBrowser(true, providers))
    }

    @Test fun retryMatchesFailedAction() {
        for (link in listOf(false, true)) {
            val failure = AccountFailure("Google unavailable", googleLink = link)
            assertTrue(failure.offersBrowser(link, providers))
            assertFalse(failure.offersBrowser(!link, providers))
        }
    }

    @Test fun retryNeedsBrowserSupport() {
        val failure = AccountFailure("Google unavailable", googleLink = false)
        assertFalse(failure.offersBrowser(false, null))
        assertFalse(failure.offersBrowser(false, providers.copy(google = false)))
        assertFalse(failure.offersBrowser(false, providers.copy(googleClients = SignInProviders.GoogleClients("web"))))
    }
}
