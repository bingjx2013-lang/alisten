package moe.dihe.alisten

import org.junit.Assert.assertThrows
import org.junit.Test

class ApiValidationTest {
    @Test fun rejectsHttpServerUrls() {
        assertThrows(IllegalArgumentException::class.java) { AlistenApi("http://example.com") }
    }
    @Test fun acceptsHttpsServerUrls() {
        AlistenApi("https://example.com")
    }
}
