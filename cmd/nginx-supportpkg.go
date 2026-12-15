/**

Copyright 2024 F5, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

**/

package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/data_collector"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/jobs"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/redact"
	"github.com/nginxinc/nginx-k8s-supportpkg/pkg/version"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func Execute() {

	var product string
	var uploadToIHealth bool
	var jobList []jobs.Job
	collector := data_collector.DataCollector{}

	var rootCmd = &cobra.Command{
		Use:   "nginx-supportpkg",
		Short: "nginx-supportpkg - a tool to create Ingress Controller diagnostics package",
		Long:  `nginx-supportpkg - a tool to create Ingress Controller diagnostics package`,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if err := collector.ValidateLogOptions(); err != nil {
				cmd.SilenceUsage = true
				cmd.SilenceErrors = true
				return err
			}
			return nil
		},
		Run: func(cmd *cobra.Command, args []string) {
			startTime := time.Now()
			err := data_collector.NewDataCollector(&collector)
			if err != nil {
				fmt.Println(fmt.Errorf("unable to start data collector: %s", err))
				os.Exit(1)
			}

			collector.Logger.Printf("Starting kubectl-nginx-supportpkg - version: %s - build: %s", version.Version, version.Build)
			collector.Logger.Printf("Input args are %v", os.Args)

			// Handle iHealth credentials if upload flag is set
			if uploadToIHealth {
				clientID := os.Getenv("IHEALTH_CLIENT_ID")
				clientSecret := os.Getenv("IHEALTH_CLIENT_SECRET")
				fmt.Println("Attempting to use iHealth Client ID from environment variable")
				fmt.Println("Attempting to use iHealth Client Secret from environment variable")

				// If environment variables are not set, prompt user
				if clientID == "" {
					fmt.Print("Enter iHealth Client ID: ")
					reader := bufio.NewReader(os.Stdin)
					input, err := reader.ReadString('\n')
					if err != nil {
						fmt.Printf("Error reading Client ID: %v\n", err)
						os.Exit(1)
					}
					clientID = strings.TrimSpace(input)
				}

				if clientSecret == "" {
					fmt.Print("Enter iHealth Client Secret: ")
					clientSecretBytes, err := term.ReadPassword(int(syscall.Stdin))
					if err != nil {
						fmt.Printf("\nError reading Client Secret: %v\n", err)
						os.Exit(1)
					}
					fmt.Println() // Print newline after silent input
					clientSecret = strings.TrimSpace(string(clientSecretBytes))
				}

				// Validate credentials are not empty
				if clientID == "" || clientSecret == "" {
					fmt.Println("Error: iHealth Client ID and Client Secret cannot be empty")
					os.Exit(1)
				}

				collector.IHealthCreds = &data_collector.IHealthCreds{
					ClientID:     clientID,
					ClientSecret: clientSecret,
				}

				collector.Logger.Printf("iHealth credentials configured for upload")
				err := data_collector.Authenticate(&collector)
				if err != nil {
					fmt.Printf("Authentication failed: %v\n", err)
					os.Exit(1)
				}
			}

			switch product {
			case "nic":
				jobList = slices.Concat(jobs.CommonJobList(), jobs.NICJobList())
			case "plm":
				jobList = slices.Concat(jobs.CommonJobList(), jobs.PLMJobList())
			case "ngf":
				jobList = slices.Concat(jobs.CommonJobList(), jobs.NGFJobList())
			case "ngx":
				jobList = slices.Concat(jobs.CommonJobList(), jobs.NGXJobList())
			case "nim":
				jobList = slices.Concat(jobs.CommonJobList(), jobs.NIMJobList())
			default:
				fmt.Printf("Error: product must be in the following list: [nic, ngf, ngx, nim, plm]\n")
				os.Exit(1)
			}

			if product != "plm" && jobs.IsPLMNamespace(&collector, cmd.Context()) {
				collector.Logger.Printf("PLM deployment detected, including PLM diagnostics")
				jobList = slices.Concat(jobList, jobs.PLMJobList())
			}

			if collector.AllNamespacesExist() {
				failedJobs := 0
				totalJobs := len(jobList)
				var jobTimings []data_collector.JobInfo
				const jobNameWidth = 30

				for _, job := range jobList {
					fmt.Printf("Running job %s", job.Name)
					// Calculate number of dots needed
					dots := jobNameWidth - len(job.Name)
					if dots < 0 {
						dots = 0
					}
					fmt.Printf("%s ", strings.Repeat(".", dots))
					// Record job start and end time to calculate duration
					jobStartTime := time.Now()
					err, skipped, files := job.Collect(&collector)
					jobEndTime := time.Now()
					duration := jobEndTime.Sub(jobStartTime)

					// Create job info record
					jobInfo := data_collector.JobInfo{
						Name:      job.Name,
						StartTime: jobStartTime.UTC().Format(time.RFC3339Nano),
						EndTime:   jobEndTime.UTC().Format(time.RFC3339Nano),
						Duration:  duration.String(),
						Files:     files,
					}

					if skipped {
						jobInfo.Status = "skipped"
						fmt.Print(" SKIPPED\n")
					} else if err != nil {
						jobInfo.Status = "failed"
						jobInfo.Error = redact.String(err.Error())
						fmt.Printf(" FAILED: %s\n", err)
						failedJobs++
					} else {
						jobInfo.Status = "completed"
						fmt.Print(" COMPLETED\n")
					}

					jobTimings = append(jobTimings, jobInfo)
				}

				// Generate manifest with job timings
				manifestData, err := collector.GenerateManifest(product, startTime, totalJobs, failedJobs, jobTimings)
				if err != nil {
					fmt.Printf("Warning: Failed to generate manifest: %v\n", err)
				} else {
					// Save manifest to base directory
					manifestPath := filepath.Join(collector.BaseDir, "manifest.json")
					err = os.WriteFile(manifestPath, manifestData, 0644)
					if err != nil {
						fmt.Printf("Warning: Failed to write manifest: %v\n", err)
					}
				}

				tarFile, err := collector.WrapUp(product)
				if err != nil {
					fmt.Println(fmt.Errorf("error when wrapping up: %s", err))
					os.Exit(1)
				} else {
					if failedJobs == 0 {
						fmt.Printf("Supportpkg successfully generated: %s\n", tarFile)
					} else {
						fmt.Printf("WARNING: %d failed job(s)\n", failedJobs)
						fmt.Printf("Supportpkg generated with warnings: %s\n", tarFile)
					}

					// Upload to iHealth if requested
					if uploadToIHealth {
						fmt.Println("Uploading support package to iHealth...")
						if err := data_collector.UploadToIHealth(&collector, tarFile); err != nil {
							fmt.Printf("Error uploading to iHealth: %v\n", err)
							// Don't exit here, just warn, as the package is already generated
						}
					}
				}
			} else {
				fmt.Println(" Error: Some namespaces do not exist")
			}
		},
	}

	rootCmd.Flags().StringSliceVarP(&collector.Namespaces, "namespace", "n", []string{}, "list of namespaces to collect information from")
	if err := rootCmd.MarkFlagRequired("namespace"); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	rootCmd.Flags().StringVarP(&product, "product", "p", "", "products to collect information from")
	if err := rootCmd.MarkFlagRequired("product"); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	rootCmd.Flags().BoolVarP(&collector.ExcludeDBData, "exclude-db-data", "d", false, "exclude DB data collection")
	rootCmd.Flags().BoolVarP(&collector.ExcludeTimeSeriesData, "exclude-time-series-data", "t", false, "exclude time series data collection")
	rootCmd.Flags().BoolVar(&collector.ExcludeAgentConfigs, "exclude-agent-configs", false, "exclude NGINX Agent config collection (NGF only)")
	rootCmd.Flags().BoolVar(&collector.ExcludeAPIStats, "exclude-api-stats", false, "exclude NGINX Plus API stats collection (NGF only)")
	rootCmd.Flags().StringVar(&collector.OutputDir, "output-dir", "", "directory to write the support package to (default: current directory)")
	rootCmd.Flags().BoolVar(&collector.Debug, "debug", false, "enable verbose [debug] log lines, written to supportpkg.log and stderr")
	rootCmd.Flags().Int64Var(&collector.LogTailLines, "tail", 0, "only collect the last N lines of each container log (default: all)")
	rootCmd.Flags().DurationVar(&collector.LogSince, "since", 0, "only collect container logs newer than this duration, for example 1h (default: all)")
	rootCmd.Flags().BoolVarP(&uploadToIHealth, "upload-to-ihealth", "u", false, "upload support package to F5 iHealth")

	versionStr := "nginx-supportpkg - version: " + version.Version + " - build: " + version.Build + "\n"
	rootCmd.SetVersionTemplate(versionStr)
	rootCmd.Version = versionStr

	rootCmd.SetUsageTemplate(
		versionStr +
			"Usage:" +
			"\n nginx-supportpkg -h|--help" +
			"\n nginx-supportpkg -v|--version" +
			"\n nginx-supportpkg [-n|--namespace] ns1 [-n|--namespace] ns2 [-p|--product] [nic,ngf,ngx,nim,plm]" +
			"\n nginx-supportpkg [-n|--namespace] ns1,ns2 [-p|--product] [nic,ngf,ngx,nim,plm]" +
			"\n nginx-supportpkg [-n|--namespace] ns1 [-n|--namespace] ns2 [-p|--product] [nim] [-d|--exclude-db-data] [-t|--exclude-time-series-data] [-u|--upload-to-ihealth]" +
			"\n nginx-supportpkg [-n|--namespace] ns1 [-p|--product] [ngf] [--exclude-agent-configs] [--exclude-api-stats]" +
			"\n nginx-supportpkg [-n|--namespace] ns1 [-p|--product] [nic,ngf,ngx,nim,plm] [--output-dir] dir [--tail] lines [--since] duration [--debug] \n")

	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
