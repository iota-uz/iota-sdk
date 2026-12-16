package didoxform

import (
	"context"
	"encoding/json"
)

var browserLabels = map[string]string{
	"ReconcileHint": "Didox уже обработал документ. Запишите его статус в задаче.",
	"Loading":       "Загружаем документ и проверяем E-IMZO…", "Checking": "Проверяем E-IMZO…",
	"Missing": "E-IMZO не найден.", "Mobile": "Подпишите на компьютере с E-IMZO.",
	"NoKeys": "Подходящих ключей нет. Добавьте ключ компании в E-IMZO и проверьте снова.",
	"Choose": "Выберите действующий ключ E-IMZO.", "Select": "Выбрать ключ", "Expired": "Срок действия истёк",
	"WrongCompany": "ИНН или ПИНФЛ не совпадает", "Expires": "Действует до", "LocalPassword": "Введите пароль в окне E-IMZO.",
	"Signing": "Подписываем в E-IMZO…", "Sending": "Отправляем в Didox…", "Slow": "Didox ещё обрабатывает запрос…",
	"Done": "Решение записано.", "Connected": "Компания подключена.", "KeyError": "Проверьте пароль и повторите ввод в окне E-IMZO.",
	"Version":         "Обновите E-IMZO до версии 6.3.5 или новее и проверьте снова.",
	"InvalidDecision": "Для отклонения укажите причину и подтвердите его.",
	"Unavailable":     "Didox сейчас недоступен. Повторите позже.", "TaskUnavailable": "Задача недоступна. Откройте её из списка задач.",
	"Offline": "Проверьте подключение к сети и повторите.", "Copied": "Ссылка скопирована.",
	"CopyFailed": "Скопируйте адрес задачи из адресной строки.", "NoActions": "Статус документа изменился. Подпись для этой задачи больше не требуется.",
	"Sign": "Подписать", "Send": "Подписать и отправить", "Untitled": "документ", "Empty": "—",
	"Draft": "Черновик", "AwaitingUs": "Ожидает нашей подписи", "AwaitingPartner": "Ожидает подписи контрагента",
	"Signed": "Подписан", "Rejected": "Отклонён", "Cancelled": "Отменён", "Invalid": "Недействителен",
	"DraftDeleted": "Черновик удалён", "OtherStatus": "Другой статус",
	"Kind000": "Произвольный документ", "Kind002": "Счёт-фактура", "Kind005": "Акт выполненных работ", "Kind007": "Договор",
	"Object000": "документ", "Object002": "счёт-фактуру", "Object005": "акт", "Object007": "договор",
}

func widgetLabels(ctx context.Context) string {
	labels := make(map[string]string, len(browserLabels))
	for name, ru := range browserLabels {
		labels[name] = tr(ctx, name, ru)
	}
	data, err := json.Marshal(labels)
	if err != nil {
		return "{}"
	}
	return string(data)
}
