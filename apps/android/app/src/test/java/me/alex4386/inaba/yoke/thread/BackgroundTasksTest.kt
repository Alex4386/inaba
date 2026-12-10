package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Test

class BackgroundTasksTest {
    private val log = ThreadLog(
        items = listOf(
            Host.ThreadLogItem.newBuilder().setTool(
                Host.ThreadLogItem.Tool.newBuilder().setId("wf")
                    .addAgents(Host.WorkflowAgent.newBuilder().setId("a1").setLabel("Find bugs"))
                    .addAgents(Host.WorkflowAgent.newBuilder().setId("a2").setDone(true)),
            ).build(),
        ),
    )

    @Test
    fun anOlderHostHasItsRunningAgentsListedFromTheLog() {
        val old = backgroundTasks(Host.Thread.newBuilder().setBackgroundAgents(1).build(), log)
        assertEquals(listOf(Triple("wf", "a1", Host.BackgroundTask.Stop.STOP_UNSPECIFIED)), old.map { Triple(it.toolCallId, it.agentId, it.stop) })
        assertEquals(Host.BackgroundTask.Kind.KIND_WORKFLOW_AGENT, old[0].kind)
        // One that counts none has none, whatever the log shows; one that lists its own is taken at its word.
        assertEquals(emptyList<Host.BackgroundTask>(), backgroundTasks(Host.Thread.getDefaultInstance(), log))
        val own = Host.BackgroundTask.newBuilder().setToolCallId("cmd").build()
        assertEquals(listOf(own), backgroundTasks(Host.Thread.newBuilder().setBackgroundAgents(1).addBackgroundTasks(own).build(), log))
    }
}
