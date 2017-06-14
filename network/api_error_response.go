package network

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"mime"
	"net/http"

	"github.com/Sirupsen/logrus"
)

type APIErrorResponse map[string]map[string][]string

func getResponseMimeType(res *http.Response) (mimeType string, err error) {
	contentType := res.Header.Get("Content-Type")

	mimeType, _, err = mime.ParseMediaType(contentType)
	if err != nil {
		return "", fmt.Errorf("Content-Type parsing error: %v", err)
	}

	return mimeType, nil
}

func logAPIErrorMessages(res *http.Response) (err error) {
	mimeType, err := getResponseMimeType(res)
	if err != nil {
		return err
	}

	if mimeType != "application/json" {
		if mimeType == "text/plain" {
			logrus.Errorln(ioutil.ReadAll(res.Body))
			return nil
		}

		return fmt.Errorf("Server should return application/json. Got: %v", mimeType)
	}

	var apiErrorResponse APIErrorResponse
	err = json.NewDecoder(res.Body).Decode(&apiErrorResponse)
	if err != nil {
		return err
	}

	for _, message := range apiErrorResponse.ErrorMessages() {
		logrus.Errorln(message)
	}

	return nil
}

func (a APIErrorResponse) ErrorMessages() []string {
	problems, ok := a["message"]
	if !ok {
		return []string{"Unknown error"}
	}

	out := []string{}
	for key, messages := range problems {
		for _, message := range messages {
			out = append(out, key+": "+message)
		}
	}

	return out
}
