package components

import "iworkflow/internal/core/i18n"

// Texts of the btw questions: the entry of the actions, the list, its cards and the answer tab.
var (
	msgBtwQuestions      = i18n.Msg{En: "btw questions", Es: "Preguntas btw", Zh: "btw 问题", De: "btw-Fragen", Fr: "Questions btw"}
	msgBtwQuestionsEmpty = i18n.Msg{En: "No btw question has been asked in this task yet.", Es: "Esta tarea aún no tiene preguntas btw.", Zh: "此任务还没有 btw 问题。", De: "In dieser Aufgabe wurde noch keine btw-Frage gestellt.", Fr: "Aucune question btw n’a encore été posée dans cette tâche."}
	msgBtwAnswering      = i18n.Msg{En: "Answering", Es: "Respondiendo", Zh: "回答中", De: "Antwort läuft", Fr: "Réponse en cours"}
	msgBtwAnswered       = i18n.Msg{En: "Answered", Es: "Respondida", Zh: "已回答", De: "Beantwortet", Fr: "Répondue"}
	msgBtwFailedStatus   = i18n.Msg{En: "Failed", Es: "Fallida", Zh: "失败", De: "Fehlgeschlagen", Fr: "Échouée"}
)
