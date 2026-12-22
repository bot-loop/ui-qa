package draft

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/bot-loop/ui-qa/testcase"
)

// Write는 dir에 새 파일만 만든다. 하나라도 실패하면 만든 파일을 모두 지운다.
func Write(dir string, cases []testcase.Case) (err error) {
	var created []string
	defer func() {
		if err == nil {
			return
		}
		for _, path := range created {
			err = errors.Join(err, os.Remove(path))
		}
	}()
	for _, c := range cases {
		// Marshal이 id 형식을 확인하므로 파일 이름이 dir 밖으로 나가지 않는다.
		data, err := testcase.Marshal(c)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, c.ID+".yaml")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		created = append(created, path)
		_, err = f.Write(data)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}
