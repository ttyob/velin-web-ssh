package app.jeex.terminal.feature.ai

import app.jeex.terminal.core.model.AiControls
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class AiAccountUsageTest {
    @Test
    fun controlsDecodeAntigravityQuotaGroups() {
        val controls = Json.decodeFromString<AiControls>(
            """
            {
              "cli":"agy",
              "accountUsage":{
                "description":"Quota explanation",
                "fetchedAt":"2026-12-13T08:00:00Z",
                "groups":[{
                  "name":"Gemini Models",
                  "buckets":[
                    {"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remainingFraction":0,"resetTime":"2026-12-13T13:58:47Z"},
                    {"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remainingFraction":1,"disabled":true}
                  ]
                }]
              }
            }
            """.trimIndent(),
        )
        val usage = controls.accountUsage ?: error("missing account usage")
        assertEquals(1, usage.groups.size)
        assertEquals(2, usage.groups.single().buckets.size)
        assertEquals(0.0, usage.groups.single().buckets.first().remainingFraction, 0.0)
        assertFalse(usage.groups.single().buckets.first().disabled)
    }

    @Test
    fun quotaLabelsAndPercentagesAreReadable() {
        assertEquals("每周剩余额度", accountQuotaBucketLabel("weekly", "Weekly"))
        assertEquals("5 小时剩余额度", accountQuotaBucketLabel("5h", "Five Hour"))
        assertEquals("99.5%", formatQuotaPercent(0.995042f))
        assertEquals("0%", formatQuotaPercent(0f))
        assertEquals("100%", formatQuotaPercent(1f))
    }
}
