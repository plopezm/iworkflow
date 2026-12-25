package components

import "iworkflow/internal/core/i18n"

// Texts of the btw questions: the entry of the actions, the list, its cards and the answer tab.
var (
	msgBtwQuestions           = i18n.Msg{En: "btw questions", Es: "Preguntas btw", Zh: "btw 问题", De: "btw-Fragen", Fr: "Questions btw"}
	msgBtwQuestionsEmpty      = i18n.Msg{En: "No btw question has been asked in this task yet.", Es: "Esta tarea aún no tiene preguntas btw.", Zh: "此任务还没有 btw 问题。", De: "In dieser Aufgabe wurde noch keine btw-Frage gestellt.", Fr: "Aucune question btw n’a encore été posée dans cette tâche."}
	msgBtwAnswering           = i18n.Msg{En: "Answering", Es: "Respondiendo", Zh: "回答中", De: "Antwort läuft", Fr: "Réponse en cours"}
	msgBtwAnswered            = i18n.Msg{En: "Answered", Es: "Respondida", Zh: "已回答", De: "Beantwortet", Fr: "Répondue"}
	msgBtwAskClosed           = i18n.Msg{En: "New questions are asked from a running task whose agent answers btw.", Es: "Las preguntas nuevas se hacen desde una tarea en curso cuyo agente admite btw.", Zh: "新问题在运行中且其智能体支持 btw 的任务中提出。", De: "Neue Fragen werden in einer laufenden Aufgabe gestellt, deren Agent btw unterstützt.", Fr: "Les nouvelles questions se posent depuis une tâche en cours dont l’agent prend en charge btw."}
	msgBtwQuestionGone        = i18n.Msg{En: "This question is no longer in the list of the task.", Es: "Esta pregunta ya no está en la lista de la tarea.", Zh: "此问题已不在任务列表中。", De: "Diese Frage ist nicht mehr in der Liste der Aufgabe.", Fr: "Cette question n’est plus dans la liste de la tâche."}
	msgBtwQuestionFallback    = i18n.Msg{En: "btw question", Es: "Pregunta btw", Zh: "btw 问题", De: "btw-Frage", Fr: "Question btw"}
	msgBtwFollowUpPlaceholder = i18n.Msg{En: "Ask a follow-up in this conversation…", Es: "Pregunta algo más en esta conversación…", Zh: "在此对话中继续提问…", De: "Stell eine Nachfrage in dieser Unterhaltung…", Fr: "Pose une question de suivi dans cette conversation…"}
	msgBtwFailedStatus        = i18n.Msg{En: "Failed", Es: "Fallida", Zh: "失败", De: "Fehlgeschlagen", Fr: "Échouée"}
)
