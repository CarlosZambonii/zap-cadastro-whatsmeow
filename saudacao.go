package main

import "time"

var lisboa *time.Location

func init() {
	loc, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		loc = time.UTC
	}
	lisboa = loc
}

func saudacao() string {
	agora := time.Now().In(lisboa)
	minutos := agora.Hour()*60 + agora.Minute()

	switch {
	case minutos < 5*60:
		return "Boa noite"
	case minutos <= 12*60:
		return "Bom dia"
	case minutos <= 18*60:
		return "Boa tarde"
	default:
		return "Boa noite"
	}
}

func mensagemBoasVindas() string {
	return saudacao() + ", obrigado pelo seu contacto.\n\n" +
		"Temos apartamentos disponíveis na Covilhã. Em que posso ser útil?"
}
