package jobs

import (
	"fmt"
	"net/http"
	"time"

	"github.com/equinor/radix-operator/api-server/api/deployments"
	"github.com/equinor/radix-operator/api-server/api/utils/logs"
	"github.com/equinor/radix-operator/api-server/internal/accounts"
	"github.com/equinor/radix-operator/api-server/internal/controller"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/gorilla/mux"
)

const rootPath = "/applications/{appName}"

type jobController struct {
	*controller.DefaultController
	cfg config.Config
}

// NewJobController Constructor
func NewJobController(cfg config.Config) controller.Controller {
	return &jobController{
		cfg: cfg,
	}
}

// GetRoutes List the supported routes of this handler
func (jc *jobController) GetRoutes() controller.Routes {
	routes := controller.Routes{
		controller.Route{
			Path:        rootPath + "/jobs",
			Method:      "GET",
			HandlerFunc: jc.GetApplicationJobs,
		},
		controller.Route{
			Path:        rootPath + "/jobs/{jobName}",
			Method:      "GET",
			HandlerFunc: jc.GetApplicationJob,
		},
		controller.Route{
			Path:        rootPath + "/jobs/{jobName}/stop",
			Method:      "POST",
			HandlerFunc: jc.StopApplicationJob,
		},
		controller.Route{
			Path:        rootPath + "/jobs/{jobName}/rerun",
			Method:      "POST",
			HandlerFunc: jc.RerunApplicationJob,
		},
		controller.Route{
			Path:        rootPath + "/jobs/{jobName}/pipelineruns/{pipelineRunName}/tasks/{taskName}/step/{stepName}",
			Method:      "GET",
			HandlerFunc: jc.GetTektonPipelineRunTaskStep,
		},
		controller.Route{
			Path:        rootPath + "/jobs/{jobName}/pipelineruns/{pipelineRunName}/tasks/{taskName}/logs/{stepName}",
			Method:      "GET",
			HandlerFunc: jc.GetTektonPipelineRunTaskStepLogs,
		},
		controller.Route{
			Path:        rootPath + "/jobs/{jobName}/logs/{stepName}",
			Method:      "GET",
			HandlerFunc: jc.GetPipelineJobStepLogs,
		},
	}

	return routes
}

// GetApplicationJobs gets pipeline-job summaries
func (jc *jobController) GetApplicationJobs(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation GET /applications/{appName}/jobs pipeline-job getApplicationJobs
	// ---
	// summary: Gets the summary of jobs for a given application
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of Radix application
	//   type: string
	//   required: true
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "200":
	//     description: "Successful operation"
	//     schema:
	//        type: "array"
	//        items:
	//           "$ref": "#/definitions/JobSummary"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]

	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	jobSummaries, err := handler.GetApplicationJobs(r.Context(), appName)

	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	jc.JSONResponse(w, r, jobSummaries)
}

// GetApplicationJob gets specific pipeline-job details
func (jc *jobController) GetApplicationJob(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation GET /applications/{appName}/jobs/{jobName} pipeline-job getApplicationJob
	// ---
	// summary: Gets the detail of a given pipeline-job for a given application
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of Radix application
	//   type: string
	//   required: true
	// - name: jobName
	//   in: path
	//   description: name of job
	//   type: string
	//   required: true
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "200":
	//     description: "Successful get job"
	//     schema:
	//        "$ref": "#/definitions/Job"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]
	jobName := mux.Vars(r)["jobName"]

	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	jobDetail, err := handler.GetApplicationJob(r.Context(), appName, jobName)

	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	jc.JSONResponse(w, r, jobDetail)
}

// StopApplicationJob Stops job
func (jc *jobController) StopApplicationJob(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation POST /applications/{appName}/jobs/{jobName}/stop pipeline-job stopApplicationJob
	// ---
	// summary: Stops job
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of application
	//   type: string
	//   required: true
	// - name: jobName
	//   in: path
	//   description: name of job
	//   type: string
	//   required: true
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "204":
	//     description: "Job stopped ok"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]
	jobName := mux.Vars(r)["jobName"]

	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	err := handler.StopJob(r.Context(), appName, jobName)

	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RerunApplicationJob Reruns the pipeline job
func (jc *jobController) RerunApplicationJob(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation POST /applications/{appName}/jobs/{jobName}/rerun pipeline-job rerunApplicationJob
	// ---
	// summary: Reruns the pipeline job
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of application
	//   type: string
	//   required: true
	// - name: jobName
	//   in: path
	//   description: name of job
	//   type: string
	//   required: true
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "200":
	//     description: "New job summary"
	//     schema:
	//        "$ref": "#/definitions/JobSummary"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]
	jobName := mux.Vars(r)["jobName"]
	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	jobSummary, err := handler.RerunJob(r.Context(), appName, jobName)

	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	jc.JSONResponse(w, r, jobSummary)
}

// GetTektonPipelineRunTaskStep Get the Tekton task step of a pipeline run
func (jc *jobController) GetTektonPipelineRunTaskStep(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation GET /applications/{appName}/jobs/{jobName}/pipelineruns/{pipelineRunName}/tasks/{taskName}/step/{stepName} pipeline-job getTektonPipelineRunTaskStep
	// ---
	// summary: Gets a step for a pipeline run task of a pipeline-job
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of Radix application
	//   type: string
	//   required: true
	// - name: jobName
	//   in: path
	//   description: Name of pipeline job
	//   type: string
	//   required: true
	// - name: pipelineRunName
	//   in: path
	//   description: Name of pipeline run
	//   type: string
	//   required: true
	// - name: taskName
	//   in: path
	//   description: Name of pipeline run task
	//   type: string
	//   required: true
	// - name: stepName
	//   in: path
	//   description: Name of pipeline run task step
	//   type: string
	//   required: true
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "200":
	//     description: "List of Pipeline Run Task Steps"
	//     schema:
	//        "$ref": "#/definitions/Step"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]
	jobName := mux.Vars(r)["jobName"]
	pipelineRunName := mux.Vars(r)["pipelineRunName"]
	taskName := mux.Vars(r)["taskName"]
	stepName := mux.Vars(r)["stepName"]

	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	taskStep, err := handler.GetTektonPipelineRunTaskStep(r.Context(), appName, jobName, pipelineRunName, taskName, stepName)

	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	jc.JSONResponse(w, r, taskStep)
}

// GetTektonPipelineRunTaskStepLogs Get step logs of a pipeline run task for a pipeline job
func (jc *jobController) GetTektonPipelineRunTaskStepLogs(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation GET /applications/{appName}/jobs/{jobName}/pipelineruns/{pipelineRunName}/tasks/{taskName}/logs/{stepName} pipeline-job getTektonPipelineRunTaskStepLogs
	// ---
	// summary: Gets logs of pipeline runs for a pipeline-job
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of Radix application
	//   type: string
	//   required: true
	// - name: jobName
	//   in: path
	//   description: Name of pipeline job
	//   type: string
	//   required: true
	// - name: pipelineRunName
	//   in: path
	//   description: Name of pipeline run
	//   type: string
	//   required: true
	// - name: taskName
	//   in: path
	//   description: Name of pipeline run task
	//   type: string
	//   required: true
	// - name: stepName
	//   in: path
	//   description: Name of pipeline run task step
	//   type: string
	//   required: true
	// - name: sinceTime
	//   in: query
	//   description: Get log only from sinceTime (example 2020-03-18T07:20:41+00:00)
	//   type: string
	//   format: date-time
	//   required: false
	// - name: lines
	//   in: query
	//   description: Get log lines (example 1000)
	//   type: string
	//   format: number
	//   required: false
	// - name: file
	//   in: query
	//   description: Get log as a file if true
	//   type: string
	//   format: boolean
	//   required: false
	// - name: follow
	//   in: query
	//   description: Get log as a server-sent event stream if true
	//   type: string
	//   format: boolean
	//   required: false
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "200":
	//     description: "Task step log"
	//     schema:
	//        type: "string"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]
	jobName := mux.Vars(r)["jobName"]
	pipelineRunName := mux.Vars(r)["pipelineRunName"]
	taskName := mux.Vars(r)["taskName"]
	stepName := mux.Vars(r)["stepName"]
	since, asFile, asFollow, logLines, err, _ := logs.GetLogParams(r)
	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	log, err := handler.GetTektonPipelineRunTaskStepLogs(r.Context(), appName, jobName, pipelineRunName, taskName, stepName, &since, logLines, asFollow)
	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}
	defer func() { _ = log.Close() }()

	if asFile {
		fileName := fmt.Sprintf("%s.log", time.Now().Format("20060102150405"))
		jc.ReaderFileResponse(w, r, log, fileName, "text/plain; charset=utf-8")
	} else if asFollow {
		jc.ReaderEventStreamResponse(w, r, log)
	} else {
		jc.ReaderResponse(w, r, log, "text/plain; charset=utf-8")
	}
}

// GetPipelineJobStepLogs Get log of a pipeline job step
func (jc *jobController) GetPipelineJobStepLogs(accounts accounts.Accounts, w http.ResponseWriter, r *http.Request) {
	// swagger:operation GET /applications/{appName}/jobs/{jobName}/logs/{stepName} pipeline-job getPipelineJobStepLogs
	// ---
	// summary: Gets logs of a pipeline job step
	// parameters:
	// - name: appName
	//   in: path
	//   description: name of Radix application
	//   type: string
	//   required: true
	// - name: jobName
	//   in: path
	//   description: Name of the pipeline job
	//   type: string
	//   required: true
	// - name: stepName
	//   in: path
	//   description: Name of the pipeline job step
	//   type: string
	//   required: true
	// - name: sinceTime
	//   in: query
	//   description: Get log only from sinceTime (example 2020-03-18T07:20:41+00:00)
	//   type: string
	//   format: date-time
	//   required: false
	// - name: lines
	//   in: query
	//   description: Get log lines (example 1000)
	//   type: string
	//   format: number
	//   required: false
	// - name: file
	//   in: query
	//   description: Get log as a file if true
	//   type: string
	//   format: boolean
	//   required: false
	// - name: follow
	//   in: query
	//   description: Get log as a server-sent event stream if true
	//   type: string
	//   format: boolean
	//   required: false
	// - name: Impersonate-User
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of test users (Required if Impersonate-Group is set)
	//   type: string
	//   required: false
	// - name: Impersonate-Group
	//   in: header
	//   description: Works only with custom setup of cluster. Allow impersonation of a comma-separated list of test groups (Required if Impersonate-User is set)
	//   type: string
	//   required: false
	// responses:
	//   "200":
	//     description: "Job step log"
	//     schema:
	//        type: "string"
	//   "401":
	//     description: "Unauthorized"
	//   "404":
	//     description: "Not found"
	appName := mux.Vars(r)["appName"]
	jobName := mux.Vars(r)["jobName"]
	stepName := mux.Vars(r)["stepName"]
	since, asFile, asFollow, logLines, err, _ := logs.GetLogParams(r)
	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}

	handler := NewJobHandler(accounts, deployments.NewDeployHandler(accounts, jc.cfg))
	log, err := handler.GetPipelineJobStepLogs(r.Context(), appName, jobName, stepName, &since, logLines, asFollow)
	if err != nil {
		jc.ErrorResponse(w, r, err)
		return
	}
	defer func() { _ = log.Close() }()

	if asFile {
		fileName := fmt.Sprintf("%s.log", time.Now().Format("20060102150405"))
		jc.ReaderFileResponse(w, r, log, fileName, "text/plain; charset=utf-8")
	} else if asFollow {
		jc.ReaderEventStreamResponse(w, r, log)
	} else {
		jc.ReaderResponse(w, r, log, "text/plain; charset=utf-8")
	}
}
